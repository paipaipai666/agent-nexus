package rag

import (
	"strings"
	"unicode/utf8"
)

var defaultSeparators = []string{"\n\n", "\n", "。", "！", "？", "；", "，", ".", "!", "?", ";", ",", " ", ""}

func ChunkText(text string, strategy string, chunkSize, chunkOverlap int) []string {
	normalized := strings.TrimSpace(text)
	if normalized == "" {
		return []string{}
	}
	if chunkSize <= 0 {
		chunkSize = 512
	}
	if chunkOverlap < 0 {
		chunkOverlap = 0
	}
	var parts []string
	switch strategy {
	case "fixed":
		parts = fixedWindowSplit(normalized, chunkSize, chunkOverlap)
	case "semantic":
		blocks := semanticBlocks(normalized)
		parts = mergeSemanticBlocks(blocks, chunkSize, chunkOverlap)
	default:
		parts = recursiveSplit(normalized, defaultSeparators, chunkSize, chunkOverlap)
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func recursiveSplit(text string, separators []string, chunkSize, chunkOverlap int) []string {
	separator := ""
	remaining := []string{}
	for index, candidate := range separators {
		if candidate == "" {
			separator = candidate
			remaining = []string{}
			break
		}
		if strings.Contains(text, candidate) {
			separator = candidate
			remaining = separators[index+1:]
			break
		}
	}
	pieces := splitWithSeparator(text, separator)
	good := []string{}
	final := []string{}
	for _, piece := range pieces {
		if runeLen(piece) < chunkSize {
			good = append(good, piece)
			continue
		}
		if len(good) > 0 {
			final = append(final, mergeSplits(good, chunkSize, chunkOverlap)...)
			good = []string{}
		}
		if len(remaining) == 0 {
			final = append(final, piece)
		} else {
			final = append(final, recursiveSplit(piece, remaining, chunkSize, chunkOverlap)...)
		}
	}
	if len(good) > 0 {
		final = append(final, mergeSplits(good, chunkSize, chunkOverlap)...)
	}
	return final
}

func splitWithSeparator(text, separator string) []string {
	if separator == "" {
		out := make([]string, 0, len([]rune(text)))
		for _, char := range text {
			out = append(out, string(char))
		}
		return out
	}
	out := []string{}
	parts := strings.Split(text, separator)
	for index, part := range parts {
		if index == 0 {
			if part != "" {
				out = append(out, part)
			}
			continue
		}
		piece := separator + part
		if piece != "" {
			out = append(out, piece)
		}
	}
	return out
}

func mergeSplits(splits []string, chunkSize, chunkOverlap int) []string {
	docs := []string{}
	current := []string{}
	total := 0
	for _, piece := range splits {
		length := runeLen(piece)
		if total+length > chunkSize && len(current) > 0 {
			docs = append(docs, strings.TrimSpace(strings.Join(current, "")))
			for total > chunkOverlap || (total+length > chunkSize && total > 0) {
				total -= runeLen(current[0])
				current = current[1:]
				if len(current) == 0 {
					break
				}
			}
		}
		current = append(current, piece)
		total += length
	}
	if len(current) > 0 {
		doc := strings.TrimSpace(strings.Join(current, ""))
		if doc != "" {
			docs = append(docs, doc)
		}
	}
	return docs
}

func fixedWindowSplit(text string, chunkSize, overlap int) []string {
	runes := []rune(text)
	step := chunkSize - overlap
	if step < 1 {
		step = 1
	}
	out := []string{}
	for start := 0; start < len(runes); start += step {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			out = append(out, chunk)
		}
	}
	return out
}

func semanticBlocks(text string) []string {
	lines := strings.Split(text, "\n")
	blocks := []string{}
	buffer := []string{}
	flush := func() {
		if len(buffer) == 0 {
			return
		}
		block := strings.TrimSpace(strings.Join(buffer, "\n"))
		buffer = nil
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	inCode := false
	codeBuffer := []string{}
	for _, line := range lines {
		stripped := strings.TrimSpace(line)
		if strings.HasPrefix(stripped, "```") || strings.HasPrefix(stripped, "~~~") {
			if !inCode {
				flush()
				inCode = true
				codeBuffer = []string{line}
			} else {
				codeBuffer = append(codeBuffer, line)
				blocks = append(blocks, strings.TrimSpace(strings.Join(codeBuffer, "\n")))
				inCode = false
				codeBuffer = nil
			}
			continue
		}
		if inCode {
			codeBuffer = append(codeBuffer, line)
			continue
		}
		if stripped == "" {
			flush()
			continue
		}
		buffer = append(buffer, line)
	}
	if inCode && len(codeBuffer) > 0 {
		blocks = append(blocks, strings.TrimSpace(strings.Join(codeBuffer, "\n")))
	}
	flush()
	return blocks
}

func mergeSemanticBlocks(blocks []string, chunkSize, overlap int) []string {
	if len(blocks) == 0 {
		return []string{}
	}
	chunks := []string{}
	buffer := blocks[0]
	for _, block := range blocks[1:] {
		candidate := strings.TrimSpace(buffer + "\n\n" + block)
		if runeLen(candidate) <= chunkSize {
			buffer = candidate
			continue
		}
		if runeLen(buffer) > chunkSize {
			chunks = append(chunks, recursiveSplit(buffer, defaultSeparators, chunkSize, overlap)...)
		} else {
			chunks = append(chunks, buffer)
		}
		buffer = block
	}
	if runeLen(buffer) > chunkSize {
		chunks = append(chunks, recursiveSplit(buffer, defaultSeparators, chunkSize, overlap)...)
	} else {
		chunks = append(chunks, buffer)
	}
	if overlap > 0 && len(chunks) > 1 {
		overlapped := []string{chunks[0]}
		for index := 1; index < len(chunks); index++ {
			previous := []rune(chunks[index-1])
			prefix := ""
			if len(previous) > overlap {
				prefix = strings.TrimSpace(string(previous[len(previous)-overlap:]))
			} else {
				prefix = strings.TrimSpace(string(previous))
			}
			if prefix != "" {
				overlapped = append(overlapped, strings.TrimSpace(prefix+"\n"+chunks[index]))
			} else {
				overlapped = append(overlapped, chunks[index])
			}
		}
		return overlapped
	}
	return chunks
}

func runeLen(text string) int { return utf8.RuneCountInString(text) }

func ChunkDocument(document Document, strategy string, chunkSize, chunkOverlap int) []Chunk {
	sections := documentSections(document)
	chunks := []Chunk{}
	for _, section := range sections {
		body := section.RawText
		if body == "" {
			body = section.IndexedText
		}
		parts := ChunkText(body, strategy, chunkSize, chunkOverlap)
		if len(parts) == 0 && strings.TrimSpace(section.IndexedText) != "" {
			parts = []string{strings.TrimSpace(section.IndexedText)}
		}
		prefix := ""
		format, _ := section.Metadata["format"].(string)
		if format == "markdown" {
			if headingPath, ok := section.Metadata["heading_path"].([]string); ok {
				prefix = strings.TrimSpace(strings.Join(headingPath, "\n"))
			}
		}
		for _, part := range parts {
			indexed := part
			if prefix != "" {
				indexed = strings.TrimSpace(prefix + "\n\n" + part)
			}
			metadata := cloneMetadata(document.Metadata)
			for key, value := range section.Metadata {
				metadata[key] = value
			}
			metadata["section_id"] = section.SectionID
			metadata["section_index"] = section.SectionIndex
			applyStructureMetadata(metadata, part)
			if headingPath, ok := section.Metadata["heading_path"].([]string); ok && len(headingPath) > 0 {
				metadata["heading_depth"] = len(headingPath)
			}
			sectionIndex := section.SectionIndex
			chunk := Chunk{
				ChunkID:         makeChunkID(document.DocumentVersion, len(chunks), indexed, metadata),
				KBID:            document.KBID,
				DocumentID:      document.DocumentID,
				DocumentVersion: document.DocumentVersion,
				ChunkIndex:      len(chunks),
				Text:            indexed,
				RawText:         part,
				IndexedText:     indexed,
				SparseText:      indexed,
				Metadata:        metadata,
				SectionIndex:    &sectionIndex,
				PageNumber:      section.PageNumber,
			}
			chunks = append(chunks, chunk)
		}
	}
	return chunks
}

func cloneMetadata(metadata map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range metadata {
		out[key] = value
	}
	return out
}

func applyStructureMetadata(metadata map[string]any, text string) {
	trimmed := strings.TrimSpace(text)
	hasCode := strings.Contains(trimmed, "```") || strings.Contains(trimmed, "~~~")
	hasList := false
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
			hasList = true
			break
		}
	}
	blockType := "paragraph"
	depth := 0
	if strings.HasPrefix(trimmed, "#") {
		blockType = "heading"
		for depth < len(trimmed) && trimmed[depth] == '#' {
			depth++
		}
	} else if hasCode {
		blockType = "code"
	} else if hasList {
		blockType = "list"
	}
	metadata["block_type"] = blockType
	metadata["has_code"] = hasCode
	metadata["has_list"] = hasList
	metadata["heading_depth"] = depth
	if _, exists := metadata["source_uri"]; !exists {
		metadata["source_uri"] = ""
	}
}

type documentSection struct {
	SectionID    string
	SectionIndex int
	RawText      string
	IndexedText  string
	Metadata     map[string]any
	PageNumber   *int
}

func documentSections(document Document) []documentSection {
	sections := []documentSection{}
	for _, raw := range document.Sections {
		mapping, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		section := documentSection{Metadata: map[string]any{}}
		section.SectionID, _ = mapping["section_id"].(string)
		if value, ok := metadataIntValue(mapping["section_index"]); ok {
			section.SectionIndex = value
		}
		section.RawText, _ = mapping["raw_text"].(string)
		section.IndexedText, _ = mapping["indexed_text"].(string)
		if metadata, ok := mapping["metadata"].(map[string]any); ok {
			for key, value := range metadata {
				section.Metadata[key] = value
			}
		}
		if value, ok := metadataIntValue(mapping["page_number"]); ok {
			section.PageNumber = &value
		}
		sections = append(sections, section)
	}
	if len(sections) > 0 {
		return sections
	}
	format, _ := document.Metadata["format"].(string)
	if format == "markdown" || strings.Contains(document.RawText, "# ") {
		return markdownSections(document)
	}
	text := document.RawText
	if text == "" {
		text = document.Content
	}
	return []documentSection{{
		SectionID: "section_0", SectionIndex: 0, RawText: text, IndexedText: text,
		Metadata: cloneMetadata(document.Metadata),
	}}
}

func markdownSections(document Document) []documentSection {
	text := document.RawText
	if text == "" {
		text = document.Content
	}
	lines := strings.Split(text, "\n")
	sections := []documentSection{}
	path := []string{}
	current := []string{}
	flush := func() {
		body := strings.TrimSpace(strings.Join(current, "\n"))
		if body == "" && len(path) == 0 {
			return
		}
		metadata := cloneMetadata(document.Metadata)
		metadata["format"] = "markdown"
		metadata["heading_path"] = append([]string(nil), path...)
		sections = append(sections, documentSection{
			SectionID: "section_" + itoaSmall(len(sections)), SectionIndex: len(sections),
			RawText: body, IndexedText: body, Metadata: metadata,
		})
		current = nil
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			level := 0
			for level < len(trimmed) && trimmed[level] == '#' {
				level++
			}
			if level > 0 && level <= 6 && len(trimmed) > level && trimmed[level] == ' ' {
				if len(current) > 0 || len(path) > 0 {
					flush()
				}
				if level <= len(path) {
					path = path[:level-1]
				}
				path = append(path, strings.TrimSpace(trimmed[level:]))
			}
		}
		current = append(current, line)
	}
	flush()
	if len(sections) == 0 {
		body := strings.TrimSpace(text)
		sections = append(sections, documentSection{
			SectionID: "section_0", SectionIndex: 0, RawText: body, IndexedText: body,
			Metadata: cloneMetadata(document.Metadata),
		})
	}
	return sections
}

func metadataIntValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	default:
		return 0, false
	}
}

func itoaSmall(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
