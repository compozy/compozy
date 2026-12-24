package chrome

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// Profiles lists the profiles that Chrome shows. The last used profile comes first. It needs no key.
func (r *Reader) Profiles(ctx context.Context) ([]Profile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readLimited(filepath.Join(r.userDataDir, "Local State"), maxLocalState)
	if err != nil {
		return nil, fileError("read the profile list", err)
	}
	// Source: chrome/common/pref_names.h and chrome/browser/profiles/profile_attributes_storage.cc.
	var state struct {
		Profile struct {
			LastUsed  string `json:"last_used"`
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
		if !validProfile(id) {
			continue
		}
		if folder, err := os.Stat(filepath.Join(r.userDataDir, id)); err != nil || !folder.IsDir() {
			continue
		}
		profiles = append(profiles, Profile{ID: id, Name: cmp.Or(info.Name, id), LastUsed: id == lastUsed})
	}
	if len(profiles) == 0 {
		return nil, fmt.Errorf("%w: no profile", ErrSourceMissing)
	}
	slices.SortFunc(profiles, func(a, b Profile) int {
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
