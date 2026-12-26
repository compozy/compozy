package chrome

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const maxLocalState = 64 << 20

// Profile is one Chrome profile.
type Profile struct {
	// ID is the folder name.
	ID       string
	Name     string
	LastUsed bool
}

// Profiles lists the profiles that the browser shows. It needs no key. The last used profile of Chrome comes
// first. Dia keeps the order that it shows.
func (r *Reader) Profiles(ctx context.Context) ([]Profile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, folders, err := r.folder.LocalState(ctx)
	if err != nil {
		return nil, err
	}
	// Source: chrome/common/pref_names.h and chrome/browser/profiles/profile_attributes_storage.cc.
	var state struct {
		Profile struct {
			LastUsed  string   `json:"last_used"`
			Order     []string `json:"profiles_order"`
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		// The error text of the decoder can quote the file.
		return nil, fmt.Errorf("%w: the profile list is not valid", ErrFormatUnknown)
	}
	lastUsed := cmp.Or(state.Profile.LastUsed, "Default")
	profiles := make([]Profile, 0, len(state.Profile.InfoCache))
	for id, info := range state.Profile.InfoCache {
		if !validProfile(id) || !slices.Contains(folders, id) {
			continue
		}
		profiles = append(profiles, Profile{ID: id, Name: cmp.Or(info.Name, id), LastUsed: id == lastUsed})
	}
	if len(profiles) == 0 {
		return nil, fmt.Errorf("%w: no profile", ErrSourceMissing)
	}
	position := func(id string) int {
		if i := slices.Index(state.Profile.Order, id); i >= 0 {
			return i
		}
		return len(state.Profile.Order)
	}
	slices.SortFunc(profiles, func(a, b Profile) int {
		if r.ownOrder {
			return cmp.Or(
				cmp.Compare(position(a.ID), position(b.ID)),
				strings.Compare(a.Name, b.Name),
				strings.Compare(a.ID, b.ID),
			)
		}
		if a.LastUsed != b.LastUsed {
			if a.LastUsed {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return profiles, nil
}

// validProfile accepts one plain folder name.
func validProfile(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`) &&
		!strings.ContainsFunc(id, unicode.IsControl)
}
