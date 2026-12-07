package rag

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func LoadDocument(path string) (string, string, map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", nil, err
	}
	return LoadDocumentData(raw, path)
}

func LoadDocumentData(raw []byte, name string) (string, string, map[string]any, error) {
	extension := strings.ToLower(filepath.Ext(name))
	format := strings.TrimPrefix(extension, ".")
	if format == "" {
		format = "txt"
	}
	metadata := map[string]any{"format": format}
	switch extension {
	case ".html", ".htm":
		text := stripHTML(string(raw))
		return text, format, metadata, nil
	case ".json":
		return string(raw), format, metadata, nil
	case ".txt", ".py", ".js", ".ts", ".java", ".go", ".rs", ".cpp", ".c", ".h",
		".rb", ".php", ".swift", ".kt", ".scala", ".sh", ".yaml", ".yml",
		".toml", ".ini", ".cfg", ".conf", ".sql", ".r", ".m":
		return CleanText(string(raw)), format, metadata, nil
	case ".docx":
		text, err := loadDOCX(raw)
		return text, format, metadata, err
	case ".xlsx":
		text, err := loadXLSX(raw)
		return text, format, metadata, err
	case ".pdf":
		text, err := loadPDF(raw)
		if err != nil {
			return "", format, metadata, err
		}
		return text, format, metadata, nil
	default:
		return string(raw), format, metadata, nil
	}
}

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)
var whitespacePattern = regexp.MustCompile(`[ \t]+`)

func stripHTML(value string) string {
	value = regexp.MustCompile(`(?is)<script.*?</script>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<style.*?</style>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(value, "\n")
	value = regexp.MustCompile(`(?i)</(p|div|li|h[1-6]|tr)>`).ReplaceAllString(value, "\n")
	value = htmlTagPattern.ReplaceAllString(value, "")
	value = html.UnescapeString(value)
	lines := []string{}
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(whitespacePattern.ReplaceAllString(line, " "))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func loadDOCX(raw []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", err
	}
	for _, file := range archive.File {
		if file.Name != "word/document.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return "", err
		}
		defer reader.Close()
		return docxText(reader)
	}
	return "", fmt.Errorf("docx has no word/document.xml")
}

func docxText(reader io.Reader) (string, error) {
	decoder := xml.NewDecoder(reader)
	builder := strings.Builder{}
	inText := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "t":
				inText = true
			case "p":
				builder.WriteString("\n")
			case "tab":
				builder.WriteString("\t")
			case "br":
				builder.WriteString("\n")
			}
		case xml.EndElement:
			if element.Name.Local == "t" {
				inText = false
			}
		case xml.CharData:
			if inText {
				builder.Write(element)
			}
		}
	}
	lines := []string{}
	for _, line := range strings.Split(builder.String(), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), nil
}

func loadXLSX(raw []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", err
	}
	shared := []string{}
	for _, file := range archive.File {
		if file.Name != "xl/sharedStrings.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return "", err
		}
		var document struct {
			Items []struct {
				Text string `xml:"t"`
			} `xml:"si"`
		}
		if err := xml.NewDecoder(reader).Decode(&document); err == nil {
			for _, item := range document.Items {
				shared = append(shared, item.Text)
			}
		}
		reader.Close()
	}
	builder := strings.Builder{}
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "xl/worksheets/sheet") || !strings.HasSuffix(file.Name, ".xml") {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		var sheet struct {
			Rows []struct {
				Cells []struct {
					Type  string `xml:"t,attr"`
					Value string `xml:"v"`
					Text  string `xml:"is>t"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if xml.Unmarshal(data, &sheet) != nil {
			continue
		}
		for _, row := range sheet.Rows {
			values := []string{}
			for _, cell := range row.Cells {
				value := cell.Value
				if cell.Type == "s" {
					if index, ok := parseCellIndex(value); ok && index < len(shared) {
						value = shared[index]
					}
				}
				if value == "" {
					value = cell.Text
				}
				values = append(values, value)
			}
			builder.WriteString(strings.Join(values, "\t") + "\n")
		}
	}
	return strings.TrimSpace(builder.String()), nil
}

func parseCellIndex(value string) (int, bool) {
	result := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, false
		}
		result = result*10 + int(char-'0')
	}
	return result, true
}

var pdfStringPattern = regexp.MustCompile(`\((?:\\.|[^\\)])*\)`)
var pdfEscapePattern = regexp.MustCompile(`\\([nrtbf()\\])`)

func loadPDF(raw []byte) (string, error) {
	builder := strings.Builder{}
	for start := 0; ; {
		streamIndex := bytes.Index(raw[start:], []byte("stream"))
		if streamIndex < 0 {
			break
		}
		streamIndex += start + len("stream")
		for streamIndex < len(raw) && (raw[streamIndex] == '\r' || raw[streamIndex] == '\n') {
			streamIndex++
		}
		endIndex := bytes.Index(raw[streamIndex:], []byte("endstream"))
		if endIndex < 0 {
			break
		}
		stream := raw[streamIndex : streamIndex+endIndex]
		start = streamIndex + endIndex + len("endstream")
		decoded := stream
		if reader, err := zlib.NewReader(bytes.NewReader(stream)); err == nil {
			inflated, err := io.ReadAll(reader)
			reader.Close()
			if err == nil {
				decoded = inflated
			}
		}
		for _, match := range pdfStringPattern.FindAll(decoded, -1) {
			text := string(match[1 : len(match)-1])
			text = pdfEscapePattern.ReplaceAllStringFunc(text, func(value string) string {
				switch value {
				case `\n`:
					return "\n"
				case `\r`:
					return "\r"
				case `\t`:
					return "\t"
				default:
					return value[1:]
				}
			})
			if strings.TrimSpace(text) != "" {
				builder.WriteString(text)
				builder.WriteString(" ")
			}
		}
	}
	text := strings.TrimSpace(builder.String())
	if text == "" {
		return "", fmt.Errorf("pdf text extraction produced no text")
	}
	return text, nil
}
