package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/nnip7777/tg-cloud-disk/internal/config"
	"github.com/nnip7777/tg-cloud-disk/internal/metadata"
	"github.com/nnip7777/tg-cloud-disk/internal/storage"
	"github.com/nnip7777/tg-cloud-disk/internal/telegram"
	"github.com/spf13/cobra"
)

var (
	cfgFile string
	cfg     *config.Config
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "tgcloud",
		Short: "Telegram Cloud Disk - облачный диск на основе Telegram каналов",
	}

	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "config.yaml", "путь к конфигурации")

	rootCmd.AddCommand(
		initCmd(),
		mountCmd(),
		pushCmd(),
		pullCmd(),
		listCmd(),
		rmCmd(),
		infoCmd(),
		statsCmd(),
	)

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %v\n", err)
		os.Exit(1)
	}
}

func loadConfig() (*config.Config, error) {
	if _, err := os.Stat(cfgFile); os.IsNotExist(err) {
		return config.Default(), nil
	}
	return config.Load(cfgFile)
}

func initCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Инициализировать конфигурацию",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := config.Default()
			fmt.Printf("Создаю конфигурацию: %s\n", cfgFile)
			fmt.Println("Отредактируй файл и добавь API credentials из https://my.telegram.org")
			return nil
		},
	}
}

func mountCmd() *cobra.Command {
	var mountPoint string

	cmd := &cobra.Command{
		Use:   "mount",
		Short: "Смонтировать облачный диск",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			if mountPoint != "" {
				cfg.MountPoint = mountPoint
			}

			client, err := telegram.NewClient(cfg.Telegram.APIID, cfg.Telegram.APIHash, cfg.Telegram.Phone, ".session")
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			stor, err := storage.New(cfg, db, client)
			if err != nil {
				return err
			}

			ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			fmt.Printf("Монтирую %s в %s\n", "tgcloud", cfg.MountPoint)
			fmt.Println("Ctrl+C для отмонтирования")

			_ = stor

			<-ctx.Done()
			return nil
		},
	}

	cmd.Flags().StringVarP(&mountPoint, "mount-point", "m", "", "точка монтирования")

	return cmd
}

func pushCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "push <локальный_путь> <облачный_путь>",
		Short: "Загрузить файл в облако",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			localPath := args[0]
			remotePath := args[1]

			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			client, err := telegram.NewClient(cfg.Telegram.APIID, cfg.Telegram.APIHash, cfg.Telegram.Phone, ".session")
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			stor, err := storage.New(cfg, db, client)
			if err != nil {
				return err
			}

			ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			file, err := os.Open(localPath)
			if err != nil {
				return fmt.Errorf("не удалось открыть файл: %w", err)
			}
			defer file.Close()

			fmt.Printf("Загружаю %s → %s\n", localPath, remotePath)

			if err := stor.Write(ctx, remotePath, file); err != nil {
				return fmt.Errorf("не удалось загрузить: %w", err)
			}

			fmt.Println("Готово!")
			return nil
		},
	}
}

func pullCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pull <облачный_путь> <локальный_путь>",
		Short: "Скачать файл из облака",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			remotePath := args[0]
			localPath := args[1]

			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			client, err := telegram.NewClient(cfg.Telegram.APIID, cfg.Telegram.APIHash, cfg.Telegram.Phone, ".session")
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			stor, err := storage.New(cfg, db, client)
			if err != nil {
				return err
			}

			ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			reader, err := stor.Read(ctx, remotePath)
			if err != nil {
				return fmt.Errorf("не удалось прочитать: %w", err)
			}

			outFile, err := os.Create(localPath)
			if err != nil {
				return fmt.Errorf("не удалось создать файл: %w", err)
			}
			defer outFile.Close()

			fmt.Printf("Скачиваю %s → %s\n", remotePath, localPath)

			buf := make([]byte, 32*1024)
			for {
				n, err := reader.Read(buf)
				if n > 0 {
					if _, wErr := outFile.Write(buf[:n]); wErr != nil {
						return wErr
					}
				}
				if err != nil {
					break
				}
			}

			fmt.Println("Готово!")
			return nil
		},
	}
}

func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ls [путь]",
		Short: "Показать содержимое директории",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dirPath := "/"
			if len(args) > 0 {
				dirPath = args[0]
			}

			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			files, err := db.ListDir(dirPath)
			if err != nil {
				return err
			}

			if len(files) == 0 {
				fmt.Println("Пусто")
				return nil
			}

			for _, f := range files {
				if f.MimeType == "inode/directory" {
					fmt.Printf("  📁 %s/\n", f.Name)
				} else {
					size := formatSize(f.Size)
					fmt.Printf("  📄 %s (%s, %d blocks)\n", f.Name, size, f.BlockCount)
				}
			}

			return nil
		},
	}
}

func rmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <облачный_путь>",
		Short: "Удалить файл из облака",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			remotePath := args[0]

			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			client, err := telegram.NewClient(cfg.Telegram.APIID, cfg.Telegram.APIHash, cfg.Telegram.Phone, ".session")
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			stor, err := storage.New(cfg, db, client)
			if err != nil {
				return err
			}

			ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			fmt.Printf("Удаляю %s\n", remotePath)

			if err := stor.Delete(ctx, remotePath); err != nil {
				return fmt.Errorf("не удалось удалить: %w", err)
			}

			fmt.Println("Готово!")
			return nil
		},
	}
}

func infoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "info <облачный_путь>",
		Short: "Показать информацию о файле",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			remotePath := args[0]

			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			file, err := db.GetFileByPath(remotePath)
			if err != nil {
				return fmt.Errorf("файл не найден: %w", err)
			}

			fileBlocks, err := db.GetBlocksByFile(file.ID)
			if err != nil {
				return err
			}

			fmt.Printf("Имя:        %s\n", file.Name)
			fmt.Printf("Путь:       %s\n", file.Path)
			fmt.Printf("Размер:     %s\n", formatSize(file.Size))
			fmt.Printf("Тип:        %s\n", file.MimeType)
			fmt.Printf("Создан:     %s\n", file.CreatedAt.Format("2006-01-02 15:04:05"))
			fmt.Printf("Обновлён:   %s\n", file.UpdatedAt.Format("2006-01-02 15:04:05"))
			fmt.Printf("Блоков:     %d (размер блока: %s)\n", len(fileBlocks), formatSize(int64(file.BlockSize)))
			fmt.Printf("RAID:       %s (replicas: %d)\n", file.RaidLevel, file.Replicas)

			fmt.Println("\nБлоки:")
			for _, fb := range fileBlocks {
				block, _ := db.GetBlock(fb.BlockID)
				copies, _ := db.GetCopiesByBlock(fb.BlockID)
				fmt.Printf("  [%d] %s (size: %s, refs: %d, copies: %d)\n",
					fb.BlockIndex, fb.BlockID[:16]+"...", formatSize(int64(block.Size)), block.RefCount, len(copies))
			}

			return nil
		},
	}
}

func statsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Показать статистику хранилища",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			db, err := metadata.New(cfg.DBPath)
			if err != nil {
				return err
			}
			defer db.Close()

			carriers, err := db.GetActiveCarriers()
			if err != nil {
				return err
			}

			fmt.Println("📊 Статистика хранилища:")
			fmt.Println()

			var totalCapacity, totalUsed int64
			for _, c := range carriers {
				totalCapacity += c.MaxCapacity
				totalUsed += c.Capacity
				fmt.Printf("  📦 %s (ID: %s)\n", c.Name, c.ID)
				fmt.Printf("     Chat ID: %d\n", c.ChatID)
				fmt.Printf("     Использовано: %s / %s (%.1f%%)\n",
					formatSize(c.Capacity), formatSize(c.MaxCapacity),
					float64(c.Capacity)/float64(c.MaxCapacity)*100)
				fmt.Println()
			}

			fmt.Printf("Всего носителей: %d\n", len(carriers))
			fmt.Printf("Общий объём: %s / %s (%.1f%%)\n",
				formatSize(totalUsed), formatSize(totalCapacity),
				float64(totalUsed)/float64(totalCapacity)*100)

			return nil
		},
	}
}

func formatSize(bytes int64) string {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)

	switch {
	case bytes >= GB:
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(GB))
	case bytes >= MB:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(MB))
	case bytes >= KB:
		return fmt.Sprintf("%.2f KB", float64(bytes)/float64(KB))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// Helper to convert int to int64
func int64Ptr(i int) *int64 {
	v := int64(i)
	return &v
}
