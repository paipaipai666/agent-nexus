package app

import (
	"errors"

	"agentnexus/internal/memory"
)

type Preference = memory.Preference

func (r *Runtime) PreferenceManager(id string) (*memory.Manager, error) {
	if id == "" {
		l, err := r.LongTermMemory()
		if err != nil {
			return nil, err
		}
		return &memory.Manager{LongTerm: l, Preferences: memory.NewPreferences(r.MemoryStore.DB, r.MemoryStore.Reader(), "")}, nil
	}
	s, ok := r.GetSession(id)
	if !ok {
		return nil, errors.New("unknown session")
	}
	return s.Memory, nil
}
