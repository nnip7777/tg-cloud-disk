package ec

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestSplitIntoBlocks(t *testing.T) {
	data := make([]byte, 1024*1024) // 1MB
	for i := range data {
		data[i] = byte(i % 256)
	}

	blocks := SplitIntoBlocks(data, 256*1024) // 256KB blocks
	if len(blocks) != 4 {
		t.Fatalf("expected 4 blocks, got %d", len(blocks))
	}

	for i, b := range blocks {
		if b.Size != 256*1024 {
			t.Errorf("block %d: expected size 256KB, got %d", i, b.Size)
		}
		hash := sha256.Sum256(b.Data)
		if fmt.Sprintf("%x", hash) != b.ID {
			t.Errorf("block %d: hash mismatch", i)
		}
	}
}

func TestEncodeDecodeRAID1(t *testing.T) {
	data := make([]byte, 512*1024) // 512KB
	for i := range data {
		data[i] = byte(i % 256)
	}

	blocks := SplitIntoBlocks(data, 256*1024)
	shards := EncodeRAID1(blocks, 2)

	if len(shards) != 2 {
		t.Fatalf("expected 2 shard groups, got %d", len(shards))
	}

	for i, group := range shards {
		if len(group) != 2 {
			t.Errorf("shard group %d: expected 2 replicas, got %d", i, len(group))
		}
	}

	decoded := DecodeRAID1(shards)
	if len(decoded) != len(blocks) {
		t.Fatalf("decoded blocks count mismatch: %d vs %d", len(decoded), len(blocks))
	}

	for i := range blocks {
		if !bytes.Equal(decoded[i].Data, blocks[i].Data) {
			t.Errorf("block %d: data mismatch after decode", i)
		}
	}
}

func TestEncodeDecodeRAID10(t *testing.T) {
	data := make([]byte, 1024*1024) // 1MB
	for i := range data {
		data[i] = byte(i % 256)
	}

	blocks := SplitIntoBlocks(data, 256*1024)
	shards := EncodeRAID10(blocks, 2, 2) // 2 blocks per stripe

	if len(shards) != 4 {
		t.Fatalf("expected 4 shard groups, got %d", len(shards))
	}

	decoded := DecodeRAID10(shards, len(blocks))
	if len(decoded) != len(blocks) {
		t.Fatalf("decoded blocks count mismatch: %d vs %d", len(decoded), len(blocks))
	}

	for i := range blocks {
		if !bytes.Equal(decoded[i].Data, blocks[i].Data) {
			t.Errorf("block %d: data mismatch after decode", i)
		}
	}
}

func TestDeduplication(t *testing.T) {
	data := make([]byte, 512*1024)
	for i := range data {
		data[i] = byte(i % 256)
	}

	blocks1 := SplitIntoBlocks(data, 256*1024)
	blocks2 := SplitIntoBlocks(data, 256*1024)

	// Same data should produce same block IDs
	for i := range blocks1 {
		if blocks1[i].ID != blocks2[i].ID {
			t.Errorf("block %d: IDs differ for same data", i)
		}
	}

	// Different data should produce different block IDs
	data2 := make([]byte, 512*1024)
	for i := range data2 {
		data2[i] = byte((i + 1) % 256)
	}
	blocks3 := SplitIntoBlocks(data2, 256*1024)

	for i := range blocks1 {
		if blocks1[i].ID == blocks3[i].ID {
			t.Errorf("block %d: IDs same for different data", i)
		}
	}
}
