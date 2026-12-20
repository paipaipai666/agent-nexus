package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type Projects struct {
	mu   sync.Mutex
	file string
}

type Workspace struct {
	Projects    []string `json:"projects"`
	LastProject string   `json:"lastProject"`
}

func samePath(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func (p *Projects) update(change func(*Workspace) error) (Workspace, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := Workspace{Projects: []string{}}
	data, err := os.ReadFile(p.file)
	if err == nil {
		err = json.Unmarshal(data, &state)
		var legacy struct {
			Project string `json:"workspace"`
		}
		if err == nil && len(state.Projects) == 0 && json.Unmarshal(data, &legacy) == nil && legacy.Project != "" {
			state.Projects = []string{legacy.Project}
			state.LastProject = legacy.Project
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Workspace{}, err
	}
	if change == nil {
		return state, nil
	}
	if err := change(&state); err != nil {
		return Workspace{}, err
	}
	f, err := os.CreateTemp(filepath.Dir(p.file), "workspace-*")
	if err != nil {
		return Workspace{}, err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(state)
	if err := errors.Join(err, f.Close()); err != nil {
		return Workspace{}, err
	}
	return state, os.Rename(f.Name(), p.file)
}

func (p *Projects) List() (Workspace, error) {
	return p.update(nil)
}

func (p *Projects) Add(path string) (Workspace, error) {
	info, err := os.Stat(path)
	if err != nil || !filepath.IsAbs(path) || !info.IsDir() {
		return Workspace{}, errors.New("项目目录不可用")
	}
	path = filepath.Clean(path)
	return p.update(func(s *Workspace) error {
		rest := slices.DeleteFunc(s.Projects, func(item string) bool { return samePath(item, path) })
		s.Projects = append([]string{path}, rest...)
		s.LastProject = path
		return nil
	})
}

func (p *Projects) Select(path string) (Workspace, error) {
	return p.update(func(s *Workspace) error {
		for _, item := range s.Projects {
			if samePath(item, path) {
				s.LastProject = item
				return nil
			}
		}
		return errors.New("项目未添加")
	})
}

func (p *Projects) Remove(path string) (Workspace, error) {
	return p.update(func(s *Workspace) error {
		s.Projects = slices.DeleteFunc(s.Projects, func(item string) bool { return samePath(item, path) })
		if samePath(s.LastProject, path) {
			s.LastProject = ""
			if len(s.Projects) > 0 {
				s.LastProject = s.Projects[0]
			}
		}
		return nil
	})
}
