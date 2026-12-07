package rag

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
)

type tensor struct {
	DataType string
	Shape    []int
	Data     []float32
}

type safetensorsFile struct {
	Tensors map[string]tensor
}

func loadSafetensors(path string) (*safetensorsFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 8 {
		return nil, fmt.Errorf("safetensors file is truncated")
	}
	headerLength := binary.LittleEndian.Uint64(raw[:8])
	if headerLength > uint64(len(raw)-8) {
		return nil, fmt.Errorf("safetensors header length invalid")
	}
	headerRaw := raw[8 : 8+headerLength]
	data := raw[8+headerLength:]
	var header map[string]json.RawMessage
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return nil, err
	}
	file := &safetensorsFile{Tensors: map[string]tensor{}}
	for name, rawEntry := range header {
		if name == "__metadata__" {
			continue
		}
		var entry struct {
			DataType string `json:"dtype"`
			Shape    []int  `json:"shape"`
			Offsets  []int  `json:"data_offsets"`
		}
		if err := json.Unmarshal(rawEntry, &entry); err != nil {
			return nil, err
		}
		if len(entry.Offsets) != 2 || entry.Offsets[0] < 0 || entry.Offsets[1] > len(data) || entry.Offsets[0] > entry.Offsets[1] {
			return nil, fmt.Errorf("invalid tensor offsets for %s", name)
		}
		segment := data[entry.Offsets[0]:entry.Offsets[1]]
		tensorValue := tensor{DataType: entry.DataType, Shape: entry.Shape}
		switch entry.DataType {
		case "F32":
			count := len(segment) / 4
			tensorValue.Data = make([]float32, count)
			for index := 0; index < count; index++ {
				tensorValue.Data[index] = math.Float32frombits(binary.LittleEndian.Uint32(segment[index*4:]))
			}
		case "I64":
			count := len(segment) / 8
			tensorValue.Data = make([]float32, count)
			for index := 0; index < count; index++ {
				value := int64(binary.LittleEndian.Uint64(segment[index*8:]))
				tensorValue.Data[index] = float32(value)
			}
		default:
			continue
		}
		file.Tensors[name] = tensorValue
	}
	return file, nil
}

func (f *safetensorsFile) get(name string) (*tensor, error) {
	value, ok := f.Tensors[name]
	if !ok {
		return nil, fmt.Errorf("missing tensor %s", name)
	}
	return &value, nil
}
