package main

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/util"
)

type profile struct{ ui, home, legacy string }

func resolveProfile(base, user, isolated, override string) (profile, error) {
	p := profile{ui: filepath.Join(base, "AgentNexus MyGo"), home: filepath.Join(user, ".agentnexus")}
	if isolated != "" {
		if !filepath.IsAbs(isolated) {
			return profile{}, errors.New("AGENTNEXUS_MYGO_PROFILE must be absolute")
		}
		p.ui, p.home = isolated, isolated
	} else {
		if strings.TrimSpace(override) != "" {
			path, err := filepath.Abs(strings.TrimSpace(override))
			if err != nil {
				return profile{}, err
			}
			p.home = path
		}
		for _, name := range []string{"AgentNexus", "agentnexus-desktop"} {
			dir := filepath.Join(base, name)
			if _, err := os.Stat(filepath.Join(dir, "workspace.json")); err == nil {
				p.legacy = dir
				break
			} else if !errors.Is(err, os.ErrNotExist) {
				return profile{}, err
			}
			if _, err := os.Stat(filepath.Join(dir, "Local Storage", "leveldb", "CURRENT")); err == nil && p.legacy == "" {
				p.legacy = dir
			}
		}
	}
	for _, dir := range []string{p.ui, p.home} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return profile{}, err
		}
	}
	if p.legacy != "" {
		target := filepath.Join(p.ui, "workspace.json")
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			old := Projects{file: filepath.Join(p.legacy, "workspace.json")}
			state, err := old.List()
			if err != nil {
				return profile{}, err
			}
			dst := Projects{file: target}
			if _, err = dst.update(func(s *Workspace) error { *s = state; return nil }); err != nil {
				return profile{}, err
			}
		} else if err != nil {
			return profile{}, err
		}
	}
	return p, nil
}

func legacyKey(k string) bool {
	switch k {
	case "agentnexus-theme", "agentnexus-accent", "agentnexus-sidebar", "agentnexus-infopanel", "agentnexus.chat-drafts.v1", "agentnexus.projects":
		return true
	}
	return strings.HasPrefix(k, "agentnexus.pending.") || strings.HasPrefix(k, "agentnexus.recovery.")
}

func decodeStorage(b []byte) (string, error) {
	if len(b) > 0 && b[0] == 1 {
		runes := make([]rune, len(b)-1)
		for i, v := range b[1:] {
			runes[i] = rune(v)
		}
		return string(runes), nil
	}
	if len(b)%2 == 1 && b[0] == 0 {
		words := make([]uint16, len(b)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(b[1+i*2:])
		}
		return string(utf16.Decode(words)), nil
	}
	return "", errors.New("unsupported legacy storage encoding")
}

func copyStorageFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func readLegacyStorage(dir string) (map[string]string, error) {
	values := map[string]string{}
	if dir == "" {
		return values, nil
	}
	path := filepath.Join(dir, "Local Storage", "leveldb")
	entries, err := os.ReadDir(path)
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "agentnexus-import-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !(name == "CURRENT" || strings.HasPrefix(name, "MANIFEST-") || strings.HasSuffix(name, ".ldb") || strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".sst")) {
			continue
		}
		if err := copyStorageFile(filepath.Join(path, name), filepath.Join(tmp, name)); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(tmp, "CURRENT")); errors.Is(err, os.ErrNotExist) && len(entries) == 0 {
		return values, nil
	}
	db, err := leveldb.OpenFile(tmp, &opt.Options{ReadOnly: true, ErrorIfMissing: true})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	prefix := []byte("_file://\x00")
	it := db.NewIterator(util.BytesPrefix(prefix), nil)
	defer it.Release()
	for it.Next() {
		key, err := decodeStorage(it.Key()[len(prefix):])
		if err != nil || !legacyKey(key) {
			continue
		}
		value, err := decodeStorage(it.Value())
		if err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, it.Error()
}
