package rag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

type KnowledgeBase struct {
	KBID           string         `json:"kb_id"`
	Namespace      string         `json:"namespace"`
	DisplayName    string         `json:"display_name"`
	CollectionName string         `json:"collection_name"`
	Description    string         `json:"description"`
	Metadata       map[string]any `json:"metadata"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type Document struct {
	DocumentID      string         `json:"document_id"`
	KBID            string         `json:"kb_id"`
	SourceID        string         `json:"source_id"`
	SourceURI       string         `json:"source_uri"`
	DocumentVersion string         `json:"document_version"`
	Content         string         `json:"content"`
	RawText         string         `json:"raw_text"`
	IndexedText     string         `json:"indexed_text"`
	SparseText      string         `json:"sparse_text"`
	Sections        []any          `json:"sections"`
	Metadata        map[string]any `json:"metadata"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
}

type Chunk struct {
	ChunkID         string         `json:"chunk_id"`
	KBID            string         `json:"kb_id"`
	DocumentID      string         `json:"document_id"`
	DocumentVersion string         `json:"document_version"`
	ChunkIndex      int            `json:"chunk_index"`
	Text            string         `json:"text"`
	RawText         string         `json:"raw_text"`
	IndexedText     string         `json:"indexed_text"`
	SparseText      string         `json:"sparse_text"`
	SectionIndex    *int           `json:"section_index"`
	PageNumber      *int           `json:"page_number"`
	Metadata        map[string]any `json:"metadata"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
}

type SearchResult struct {
	ID          string         `json:"id"`
	Text        string         `json:"text"`
	Score       float64        `json:"score"`
	Source      string         `json:"source"`
	Metadata    map[string]any `json:"metadata"`
	ContextText string         `json:"context_text,omitempty"`
	Citation    string         `json:"citation,omitempty"`
}

func digest24(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:12])
}

func stableMetadata(metadata map[string]any) string {
	if len(metadata) == 0 {
		return ""
	}
	raw, _ := json.Marshal(sortedMetadata(metadata))
	return string(raw)
}

func sortedMetadata(metadata map[string]any) map[string]any {
	keys := make([]string, 0, len(metadata))
	for key := range metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := map[string]any{}
	for _, key := range keys {
		out[key] = metadata[key]
	}
	return out
}

func makeSourceID(sourceURI string) string {
	normalized := stringsReplaceBackslash(sourceURI)
	return "src_" + digest24(normalized)
}

func makeDocumentVersion(sourceID, content string, metadata map[string]any) string {
	return "doc_" + digest24(sourceID+"\x1f"+content+"\x1f"+stableMetadata(metadata))
}

func makeChunkID(documentVersion string, chunkIndex int, text string, metadata map[string]any) string {
	return "chunk_" + digest24(documentVersion+"\x1f"+itoa(chunkIndex)+"\x1f"+text+"\x1f"+stableMetadata(metadata))
}

func stringsReplaceBackslash(value string) string {
	trimmed := stringsTrimSpace(value)
	return stringsReplaceAll(trimmed, "\\", "/")
}
