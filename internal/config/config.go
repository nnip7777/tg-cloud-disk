package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Telegram   TelegramConfig `yaml:"telegram"`
	Storage    StorageConfig  `yaml:"storage"`
	MountPoint string         `yaml:"mount_point"`
	DBPath     string         `yaml:"db_path"`
}

type TelegramConfig struct {
	APIID   int    `yaml:"api_id"`
	APIHash string `yaml:"api_hash"`
	Phone   string `yaml:"phone"`
}

type StorageConfig struct {
	RaidLevel  string          `yaml:"raid_level"`
	Replicas   int             `yaml:"replicas"`
	StripeSize int64           `yaml:"stripe_size"`
	BlockSize  int             `yaml:"block_size"`
	Carriers   []CarrierConfig `yaml:"carriers"`
	Cache      CacheConfig     `yaml:"cache"`
}

type CarrierConfig struct {
	ID          string `yaml:"id"`
	Name        string `yaml:"name"`
	ChatID      int64  `yaml:"chat_id"`
	FolderID    *int   `yaml:"folder_id"`
	MaxCapacity int64  `yaml:"max_capacity"`
	BlockSize   *int   `yaml:"block_size"` // override global block_size
}

type CacheConfig struct {
	MaxSize  int64  `yaml:"max_size"`
	Eviction string `yaml:"eviction"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Storage: StorageConfig{
			RaidLevel:  "raid1",
			Replicas:   2,
			StripeSize: 536870912,
			BlockSize:  262144,
			Cache: CacheConfig{
				MaxSize:  10737418240,
				Eviction: "lru",
			},
		},
		DBPath:     "tgcloud.db",
		MountPoint: "/mnt/tgcloud",
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

func Default() *Config {
	return &Config{
		Storage: StorageConfig{
			RaidLevel:  "raid1",
			Replicas:   2,
			StripeSize: 536870912,
			BlockSize:  262144,
			Cache: CacheConfig{
				MaxSize:  10737418240,
				Eviction: "lru",
			},
		},
		DBPath:     "tgcloud.db",
		MountPoint: "/mnt/tgcloud",
	}
}
