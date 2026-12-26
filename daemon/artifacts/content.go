package artifacts

import (
	"os"
	"slices"
)

// Open returns an authorized immutable content stream and its metadata.
func (s *Service) Open(id, revision string, allowUnpublished bool) (*os.File, Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return nil, Revision{}, ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 {
		return nil, Revision{}, ErrMissing
	}
	a := s.artifacts[idx]
	if !a.Published && !allowUnpublished {
		return nil, Revision{}, ErrMissing
	}
	ri := slices.IndexFunc(a.Revisions, func(r Revision) bool { return r.ID == revision })
	if ri < 0 {
		return nil, Revision{}, ErrMissing
	}
	r := a.Revisions[ri]
	f, err := os.Open(s.blob(r.ID))
	return f, r, err
}
