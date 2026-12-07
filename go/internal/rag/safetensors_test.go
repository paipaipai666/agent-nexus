package rag

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSafetensors(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "model.safetensors")
	header, _ := json.Marshal(map[string]any{
		"weight": map[string]any{"dtype": "F32", "shape": []int{2}, "data_offsets": []int{0, 8}},
	})
	raw := make([]byte, 8+len(header)+8)
	binary.LittleEndian.PutUint64(raw[:8], uint64(len(header)))
	copy(raw[8:], header)
	binary.LittleEndian.PutUint32(raw[8+len(header):], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(raw[8+len(header)+4:], math.Float32bits(-2.0))
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := loadSafetensors(path)
	if err != nil {
		t.Fatal(err)
	}
	tensor, err := file.get("weight")
	if err != nil {
		t.Fatal(err)
	}
	if len(tensor.Data) != 2 || tensor.Data[0] != 1.5 || tensor.Data[1] != -2 {
		t.Fatalf("tensor: %+v", tensor)
	}
}
