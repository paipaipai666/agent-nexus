package rag

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestChunkingParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/chunking.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []struct {
		Name      string   `json:"name"`
		Text      string   `json:"text"`
		Size      int      `json:"size"`
		Overlap   int      `json:"overlap"`
		Fixed     []string `json:"fixed"`
		Recursive []string `json:"recursive"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, testCase := range cases {
		fixed := ChunkText(testCase.Text, "fixed", testCase.Size, testCase.Overlap)
		if !reflect.DeepEqual(fixed, testCase.Fixed) {
			t.Fatalf("%s fixed mismatch:\n got %#v\nwant %#v", testCase.Name, fixed, testCase.Fixed)
		}
		recursive := ChunkText(testCase.Text, "recursive", testCase.Size, testCase.Overlap)
		if !reflect.DeepEqual(recursive, testCase.Recursive) {
			t.Fatalf("%s recursive mismatch:\n got %#v\nwant %#v", testCase.Name, recursive, testCase.Recursive)
		}
	}
}
