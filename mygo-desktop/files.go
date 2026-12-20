package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

type Files struct{}

type Attachment struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	OK   bool   `json:"ok"`
}

func (Files) Stat(paths []string) []Attachment {
	results := make([]Attachment, len(paths))
	for i, path := range paths {
		results[i] = Attachment{Path: path, Name: filepath.Base(path)}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			results[i].OK = true
			results[i].Size = info.Size()
		}
	}
	return results
}

func (Files) PickDirectory(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择工作区文件夹", Directory: true})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (f Files) PickFiles(ctx context.Context) ([]Attachment, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择附件", Multiple: true})
	if err != nil {
		return nil, err
	}
	return f.Stat(paths), nil
}
