package acpadapter

import (
	"time"

	"github.com/Masterminds/semver/v3"
)

// releaseMinAge keeps a release that its author pulls on the first day away from
// users. It counts from the publish time, so daily releases cannot restart it.
const releaseMinAge = 24 * time.Hour

const maxAttempts = 2

type release struct {
	version     string
	publishedAt time.Time
}

func newer(candidate, current string) bool {
	next, err := semver.StrictNewVersion(candidate)
	if err != nil || next.Prerelease() != "" {
		return false
	}
	installed, err := semver.StrictNewVersion(current)
	return err != nil || next.GreaterThan(installed)
}

// floor is the version that a candidate must exceed. After a rollback, the
// rejected version also counts, so the same release does not return by itself.
func (r record) floor() string {
	if r.Rejected != "" && newer(r.Rejected, r.Active) {
		return r.Rejected
	}
	return r.Active
}

// candidates returns the releases that can replace the active version, newest first.
func (r record) candidates(releases []release, baseline string, now time.Time, minAge time.Duration) []string {
	floor := r.floor()
	var found []string
	add := func(version string) {
		_, blocked := r.Blocked[version]
		// An automatic update stops after two attempts. A user can still ask for one.
		exhausted := minAge > 0 && r.Attempts[version] >= maxAttempts
		if blocked || exhausted || !newer(version, floor) {
			return
		}
		at := len(found)
		for i, other := range found {
			if other == version {
				return
			}
			if newer(version, other) {
				at = i
				break
			}
		}
		found = append(found[:at], append([]string{version}, found[at:]...)...)
	}
	add(baseline)
	for _, item := range releases {
		if !item.publishedAt.IsZero() && now.Sub(item.publishedAt) >= minAge {
			add(item.version)
		}
	}
	return found
}

// supportsNode reports whether the package accepts this Node version. An unknown
// constraint or version does not exclude a package, because npm only warns.
func supportsNode(constraint, node string) bool {
	if constraint == "" || node == "" {
		return true
	}
	allowed, err := semver.NewConstraint(constraint)
	if err != nil {
		return true
	}
	version, err := semver.NewVersion(node)
	return err != nil || allowed.Check(version)
}
