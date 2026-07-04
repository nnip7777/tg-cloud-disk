package telegram

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

type Client struct {
	client   *telegram.Client
	api      *tg.Client
	session  string
	phone    string
}

type UploadedFile struct {
	CarrierID string
	MessageID int64
	Size      int64
}

func NewClient(apiID int, apiHash, phone, sessionDir string) (*Client, error) {
	if err := os.MkdirAll(sessionDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create session dir: %w", err)
	}

	sessionFile := filepath.Join(sessionDir, "session.json")
	storage := session.FileStorage(sessionFile)

	client := telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: storage,
	})

	return &Client{
		client:  client,
		phone:   phone,
		session: sessionFile,
	}, nil
}

func (c *Client) Start(ctx context.Context) error {
	return c.client.Run(ctx, func(ctx context.Context) error {
		c.api = c.client.API()

		status, err := c.client.Auth().Status(ctx)
		if err != nil {
			return err
		}

		if !status.Authorized {
			if err := c.authenticate(ctx); err != nil {
				return err
			}
		}

		<-ctx.Done()
		return ctx.Err()
	})
}

func (c *Client) authenticate(ctx context.Context) error {
	authClient := c.client.Auth()

	if _, err := authClient.SendCode(ctx, c.phone, auth.CodeRequest{}); err != nil {
		return fmt.Errorf("failed to send code: %w", err)
	}

	fmt.Printf("Enter code sent to %s: ", c.phone)
	var code string
	fmt.Scanln(&code)

	if _, err := authClient.SignIn(ctx, c.phone, code); err != nil {
		return fmt.Errorf("failed to sign in: %w", err)
	}

	return nil
}

func (c *Client) API() *tg.Client {
	return c.api
}

func (c *Client) UploadFile(ctx context.Context, reader io.Reader, fileName string, fileSize int64, chatID int64) (*UploadedFile, error) {
	if c.api == nil {
		return nil, fmt.Errorf("client not connected")
	}

	file, ok := reader.(*os.File)
	if !ok {
		tmpFile, err := os.CreateTemp("", "tgcloud-*")
		if err != nil {
			return nil, fmt.Errorf("failed to create temp file: %w", err)
		}
		defer os.Remove(tmpFile.Name())
		defer tmpFile.Close()

		if _, err := io.Copy(tmpFile, reader); err != nil {
			return nil, fmt.Errorf("failed to write temp file: %w", err)
		}
		file = tmpFile
		file.Seek(0, 0)
	}

	inputFile := &tg.InputFile{
		ID:       0,
		Name:     fileName,
		MimeType: "application/octet-stream",
	}

	uploaded, err := c.api.Upload.UploadFile(ctx, &tg.UploadUploadFileRequest{
		Bot:      false,
		File:     inputFile,
		FileSize: fileSize,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to upload file: %w", err)
	}

	sent, err := c.api.Messages.SendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: &tg.InputPeerChannel{
			ChannelID: chatID,
		},
		Media: &tg.InputMediaDocument{
			Document: &tg.InputDocument{
				ID:         uploaded.ID,
				AccessHash: uploaded.ID,
			},
		},
		Message: fileName,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to send media: %w", err)
	}

	return &UploadedFile{
		CarrierID: fmt.Sprintf("%d", chatID),
		MessageID: sent.(*tg.UpdateShortSentMessage).MessageID,
		Size:      fileSize,
	}, nil
}

func (c *Client) DownloadFile(ctx context.Context, chatID, messageID int64, writer io.Writer) error {
	if c.api == nil {
		return fmt.Errorf("client not connected")
	}

	messages, err := c.api.Messages.GetMessages(ctx, &tg.MessagesGetMessagesRequest{
		ID: []tg.InputMessageClass{
			&tg.InputMessageID{ID: messageID},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to get message: %w", err)
	}

	if len(messages.Messages) == 0 {
		return fmt.Errorf("message not found")
	}

	msg, ok := messages.Messages[0].(*tg.Message)
	if !ok {
		return fmt.Errorf("unexpected message type")
	}

	doc, ok := msg.Media.(*tg.MessageMediaDocument)
	if !ok {
		return fmt.Errorf("message does not contain document")
	}

	document, ok := doc.Document.(*tg.Document)
	if !ok {
		return fmt.Errorf("document is not accessible")
	}

	location := &tg.InputDocumentFileLocation{
		ID:            document.ID,
		AccessHash:    document.AccessHash,
		FileReference: document.FileReference,
	}

	for _, attr := range document.Attributes {
		if sizeAttr, ok := attr.(*tg.DocumentAttributeFileSize); ok {
			_ = sizeAttr.Size
			break
		}
	}

	chunkSize := 512 * 1024
	var offset int64

	for {
		chunk, err := c.api.Upload.GetFile(ctx, &tg.UploadGetFileRequest{
			Bot:      false,
			Location: location,
			Offset:   offset,
			Limit:    chunkSize,
		})
		if err != nil {
			return fmt.Errorf("failed to download chunk at offset %d: %w", offset, err)
		}

		if len(chunk.Bytes) == 0 {
			break
		}

		if _, err := writer.Write(chunk.Bytes); err != nil {
			return fmt.Errorf("failed to write chunk: %w", err)
		}

		offset += int64(len(chunk.Bytes))

		if len(chunk.Bytes) < chunkSize {
			break
		}
	}

	return nil
}

func (c *Client) DeleteMessage(ctx context.Context, chatID, messageID int64) error {
	if c.api == nil {
		return fmt.Errorf("client not connected")
	}

	_, err := c.api.Messages.DeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
		Revoke: true,
		ID:     []int{int(messageID)},
	})
	return err
}

type CarrierManager struct {
	client   *Client
	carriers []CarrierInfo
	mu       sync.RWMutex
	index    int
}

type CarrierInfo struct {
	ID        string
	ChatID    int64
	FolderID  *int
	BlockSize *int // override global block_size
}

func NewCarrierManager(client *Client, carriers []CarrierInfo) *CarrierManager {
	return &CarrierManager{
		client:   client,
		carriers: carriers,
	}
}

func (cm *CarrierManager) PeekNext() CarrierInfo {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	return cm.carriers[cm.index]
}

func (cm *CarrierManager) NextCarrier() CarrierInfo {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	ch := cm.carriers[cm.index]
	cm.index = (cm.index + 1) % len(cm.carriers)
	return ch
}

func (cm *CarrierManager) AllCarriers() []CarrierInfo {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	result := make([]CarrierInfo, len(cm.carriers))
	copy(result, cm.carriers)
	return result
}

func (cm *CarrierManager) UploadToNext(ctx context.Context, reader io.Reader, fileName string, fileSize int64) (*UploadedFile, error) {
	ch := cm.NextCarrier()
	return cm.client.UploadFile(ctx, reader, fileName, fileSize, ch.ChatID)
}
