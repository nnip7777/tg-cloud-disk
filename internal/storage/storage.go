package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nnip7777/tg-cloud-disk/internal/config"
	"github.com/nnip7777/tg-cloud-disk/internal/ec"
	"github.com/nnip7777/tg-cloud-disk/internal/metadata"
	"github.com/nnip7777/tg-cloud-disk/internal/telegram"
)

type Storage struct {
	db     *metadata.DB
	client *telegram.Client
	chMgr  *telegram.CarrierManager
	cfg    *config.Config
	mu     sync.RWMutex
}

func New(cfg *config.Config, db *metadata.DB, client *telegram.Client) (*Storage, error) {
	var carriers []telegram.CarrierInfo
	for _, ch := range cfg.Storage.Carriers {
		carriers = append(carriers, telegram.CarrierInfo{
			ID:        ch.ID,
			ChatID:    ch.ChatID,
			FolderID:  ch.FolderID,
			BlockSize: ch.BlockSize,
		})
	}

	chMgr := telegram.NewCarrierManager(client, carriers)

	return &Storage{
		db:     db,
		client: client,
		chMgr:  chMgr,
		cfg:    cfg,
	}, nil
}

func (s *Storage) Write(ctx context.Context, path string, reader io.Reader) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := io.ReadAll(reader)
	if err != nil {
		return fmt.Errorf("failed to read data: %w", err)
	}

	fileID := uuid.New().String()
	fileName := filepath.Base(path)
	fileSize := int64(len(data))

	raidLevel := ec.RAIDLevel(s.cfg.Storage.RaidLevel)
	replicas := s.cfg.Storage.Replicas
	blockSize := s.cfg.Storage.BlockSize
	stripeSize := s.cfg.Storage.StripeSize

	// Check if we have a carrier with custom block_size
	ch := s.chMgr.PeekNext()
	if ch.BlockSize != nil {
		blockSize = *ch.BlockSize
	}

	blocks := ec.SplitIntoBlocks(data, blockSize)

	var fileBlocks []*metadata.FileBlock
	for i, block := range blocks {
		existingBlock, err := s.db.GetBlock(block.ID)
		if err == nil && existingBlock != nil {
			s.db.IncrementBlockRefCount(block.ID)
		} else {
			s.db.CreateBlock(&metadata.Block{
				ID:        block.ID,
				Size:      block.Size,
				RefCount:  1,
				CreatedAt: time.Now(),
			})
		}

		fileBlocks = append(fileBlocks, &metadata.FileBlock{
			FileID:     fileID,
			BlockIndex: i,
			BlockID:    block.ID,
		})
	}

	file := &metadata.File{
		ID:         fileID,
		Name:       fileName,
		Path:       path,
		Size:       fileSize,
		MimeType:   "application/octet-stream",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		BlockCount: len(blocks),
		RaidLevel:  string(raidLevel),
		Replicas:   replicas,
		BlockSize:  blockSize,
	}

	if err := s.db.CreateFile(file); err != nil {
		return fmt.Errorf("failed to create file metadata: %w", err)
	}

	for _, fb := range fileBlocks {
		if err := s.db.CreateFileBlock(fb); err != nil {
			return fmt.Errorf("failed to create file block: %w", err)
		}
	}

	var shards [][]ec.Shard
	switch raidLevel {
	case ec.RAID1:
		shards = ec.EncodeRAID1(blocks, replicas)
	case ec.RAID10:
		shards = ec.EncodeRAID10(blocks, replicas, int(stripeSize))
	default:
		return fmt.Errorf("unsupported RAID level: %s", raidLevel)
	}

	for _, shardGroup := range shards {
		for _, shard := range shardGroup {
			existingCopies, _ := s.db.GetCopiesByBlock(shard.BlockID)
			if len(existingCopies) >= replicas {
				continue
			}

			ch := s.chMgr.NextCarrier()

			uploaded, err := s.client.UploadFile(ctx, bytes.NewReader(shard.Data), fmt.Sprintf("%s_%d", shard.BlockID[:8], shard.Index), int64(len(shard.Data)), ch.ChatID)
			if err != nil {
				return fmt.Errorf("failed to upload shard %d: %w", shard.Index, err)
			}

			bc := &metadata.BlockCopy{
				BlockID:   shard.BlockID,
				CarrierID: ch.ID,
				MessageID: uploaded.MessageID,
				Stripe:    shard.Stripe,
			}

			if err := s.db.CreateBlockCopy(bc); err != nil {
				return fmt.Errorf("failed to create block copy: %w", err)
			}
		}
	}

	return nil
}

func (s *Storage) Read(ctx context.Context, path string) (io.Reader, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	file, err := s.db.GetFileByPath(path)
	if err != nil {
		return nil, fmt.Errorf("file not found: %w", err)
	}

	fileBlocks, err := s.db.GetBlocksByFile(file.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to get file blocks: %w", err)
	}

	var result []byte
	for _, fb := range fileBlocks {
		copies, err := s.db.GetCopiesByBlock(fb.BlockID)
		if err != nil || len(copies) == 0 {
			return nil, fmt.Errorf("no copies found for block %s", fb.BlockID)
		}

		copy := copies[0]
		var buf bytes.Buffer
		if err := s.client.DownloadFile(ctx, 0, copy.MessageID, &buf); err != nil {
			return nil, fmt.Errorf("failed to download block %s: %w", fb.BlockID, err)
		}

		result = append(result, buf.Bytes()...)
	}

	return bytes.NewReader(result), nil
}

func (s *Storage) Delete(ctx context.Context, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	file, err := s.db.GetFileByPath(path)
	if err != nil {
		return fmt.Errorf("file not found: %w", err)
	}

	fileBlocks, err := s.db.GetBlocksByFile(file.ID)
	if err != nil {
		return fmt.Errorf("failed to get file blocks: %w", err)
	}

	for _, fb := range fileBlocks {
		s.db.DecrementBlockRefCount(fb.BlockID)

		block, err := s.db.GetBlock(fb.BlockID)
		if err == nil && block.RefCount <= 0 {
			copies, _ := s.db.GetCopiesByBlock(fb.BlockID)
			for _, copy := range copies {
				s.client.DeleteMessage(ctx, 0, copy.MessageID)
			}
			s.db.DeleteBlockCopies(fb.BlockID)
			s.db.DeleteBlock(fb.BlockID)
		}
	}

	s.db.DeleteFile(file.ID)
	return nil
}

func (s *Storage) List(ctx context.Context, dirPath string) ([]*metadata.File, error) {
	return s.db.ListDir(dirPath)
}

func (s *Storage) Stat(ctx context.Context, path string) (*metadata.File, error) {
	return s.db.GetFileByPath(path)
}

func (s *Storage) Mkdir(ctx context.Context, path string) error {
	file := &metadata.File{
		ID:         uuid.New().String(),
		Name:       filepath.Base(path),
		Path:       path,
		Size:       0,
		MimeType:   "inode/directory",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		BlockCount: 0,
		RaidLevel:  s.cfg.Storage.RaidLevel,
		Replicas:   s.cfg.Storage.Replicas,
		BlockSize:  s.cfg.Storage.BlockSize,
	}
	return s.db.CreateFile(file)
}
