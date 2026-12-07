package app

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxAttachments = 10
const maxImageBytes = 5 * 1024 * 1024

var imageExtensions = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp",
}

func prepareAttachments(attachments []map[string]any, vision bool) ([]map[string]any, []string, string, error) {
	if len(attachments) == 0 {
		return nil, nil, "", nil
	}
	if len(attachments) > maxAttachments {
		return nil, nil, "", fmt.Errorf("附件过多: 最多 %d 个，收到 %d 个", maxAttachments, len(attachments))
	}
	missing := []string{}
	oversize := []string{}
	images := []map[string]any{}
	paths := []string{}
	notes := []string{}
	for _, attachment := range attachments {
		path, _ := attachment["path"].(string)
		name, _ := attachment["name"].(string)
		mime, _ := attachment["mime"].(string)
		if name == "" {
			name = filepath.Base(path)
		}
		if mime == "" {
			mime = "application/octet-stream"
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			missing = append(missing, path)
			continue
		}
		extension := strings.ToLower(filepath.Ext(path))
		imageMime, isImage := imageExtensions[extension]
		if strings.HasPrefix(mime, "image/") && isImage {
			mime = imageMime
		} else {
			isImage = false
		}
		if isImage && info.Size() > maxImageBytes {
			oversize = append(oversize, path)
			continue
		}
		paths = append(paths, path)
		note := ""
		if isImage && vision {
			raw, err := os.ReadFile(path)
			if err != nil {
				missing = append(missing, path)
				continue
			}
			images = append(images, map[string]any{
				"media_type": mime,
				"data_url":   "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw),
			})
			note = "— 图片内容已随本条消息直接提供给模型"
		} else if isImage {
			note = "— 当前模型未启用视觉，仅提供路径"
		} else {
			note = "— 已授权读取，用 file_read 工具打开此绝对路径"
		}
		notes = append(notes, fmt.Sprintf("- %s (%s, %s) %s", path, mime, humanSize(info.Size()), note))
	}
	if len(missing) > 0 || len(oversize) > 0 {
		parts := []string{}
		if len(missing) > 0 {
			parts = append(parts, "附件不存在: "+strings.Join(missing, "; "))
		}
		if len(oversize) > 0 {
			parts = append(parts, fmt.Sprintf("图片超过 %dMB: %s", maxImageBytes/(1024*1024), strings.Join(oversize, "; ")))
		}
		return nil, nil, "", fmt.Errorf("附件不可用: %s", strings.Join(parts, "；"))
	}
	note := "\n\n[附件]\n" + strings.Join(notes, "\n")
	if len(images) == 0 {
		images = nil
	}
	return images, paths, note, nil
}

func humanSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
}
