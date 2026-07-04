package ec

import (
	"crypto/sha256"
	"fmt"
)

type RAIDLevel string

const (
	RAID1  RAIDLevel = "raid1"
	RAID10 RAIDLevel = "raid10"
)

const DefaultBlockSize = 262144 // 256KB

type Block struct {
	ID       string // SHA-256 хеш
	Data     []byte
	Size     int
	RefCount int
}

type Shard struct {
	BlockID   string
	Index     int
	Stripe    int
	Data      []byte
	CarrierID string
}

type RAIDConfig struct {
	Level      RAIDLevel
	Replicas   int
	StripeSize int
	BlockSize  int
}

func SplitIntoBlocks(data []byte, blockSize int) []Block {
	if blockSize <= 0 {
		blockSize = DefaultBlockSize
	}

	var blocks []Block
	for i := 0; i < len(data); i += blockSize {
		end := i + blockSize
		if end > len(data) {
			end = len(data)
		}

		blockData := data[i:end]
		hash := sha256.Sum256(blockData)
		blockID := fmt.Sprintf("%x", hash)

		blocks = append(blocks, Block{
			ID:       blockID,
			Data:     blockData,
			Size:     len(blockData),
			RefCount: 1,
		})
	}

	return blocks
}

func EncodeRAID1(blocks []Block, replicas int) [][]Shard {
	result := make([][]Shard, len(blocks))

	for i, block := range blocks {
		shards := make([]Shard, replicas)
		for j := 0; j < replicas; j++ {
			shards[j] = Shard{
				BlockID: block.ID,
				Index:   i,
				Stripe:  0,
				Data:    block.Data,
			}
		}
		result[i] = shards
	}

	return result
}

func EncodeRAID10(blocks []Block, replicas int, stripeSize int) [][]Shard {
	if stripeSize <= 0 {
		stripeSize = len(blocks)
	}

	var result [][]Shard

	for stripeStart := 0; stripeStart < len(blocks); stripeStart += stripeSize {
		stripeEnd := stripeStart + stripeSize
		if stripeEnd > len(blocks) {
			stripeEnd = len(blocks)
		}

		stripeBlocks := blocks[stripeStart:stripeEnd]

		for stripeIdx, block := range stripeBlocks {
			shards := make([]Shard, replicas)
			for j := 0; j < replicas; j++ {
				shards[j] = Shard{
					BlockID: block.ID,
					Index:   stripeStart + stripeIdx,
					Stripe:  stripeStart / stripeSize,
					Data:    block.Data,
				}
			}
			result = append(result, shards)
		}
	}

	return result
}

func DecodeRAID1(shards [][]Shard) []Block {
	result := make([]Block, len(shards))

	for i, group := range shards {
		if len(group) == 0 {
			continue
		}

		shard := group[0]
		result[i] = Block{
			ID:   shard.BlockID,
			Data: shard.Data,
			Size: len(shard.Data),
		}
	}

	return result
}

func DecodeRAID10(shards [][]Shard, totalBlocks int) []Block {
	result := make([]Block, totalBlocks)

	for _, group := range shards {
		if len(group) == 0 {
			continue
		}

		shard := group[0]
		if shard.Index < totalBlocks {
			result[shard.Index] = Block{
				ID:   shard.BlockID,
				Data: shard.Data,
				Size: len(shard.Data),
			}
		}
	}

	return result
}

func VerifyBlock(data []byte, expectedHash string) bool {
	hash := sha256.Sum256(data)
	return fmt.Sprintf("%x", hash) == expectedHash
}
