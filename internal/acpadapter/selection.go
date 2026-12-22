package acpadapter

import (
	"slices"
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

// registryAnswer is one answer of the registry for a package.
type registryAnswer struct {
	latest   string
	releases []release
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

// allowed reports whether the author still recommends this version or an older one.
func (r record) allowed(version string) bool {
	return r.Latest == "" || !newer(version, r.Latest)
}

// candidates returns the releases that can replace the active version, newest first.
// An empty answer means that the registry was not read in this pass.
func (r record) candidates(found registryAnswer, baseline string, now time.Time, minAge time.Duration) []string {
	usable := func(version string) bool {
		_, blocked := r.Blocked[version]
		// An automatic update stops after two defects of a version. A user can still ask for one.
		return !blocked && (minAge == 0 || r.Attempts[version] < maxAttempts)
	}
	if found.latest != "" {
		r.Latest = found.latest
		// An author withdraws a release when the tag moves back. npx follows the tag
		// at once, so the minimum age does not apply. The hold of a user has priority.
		if r.Active != "" && r.Rejected == "" && newer(r.Active, found.latest) {
			if !usable(found.latest) {
				return nil
			}
			return []string{found.latest}
		}
	}
	floor := r.floor()
	var versions []string
	add := func(version string) {
		if !usable(version) || !r.allowed(version) || !newer(version, floor) {
			return
		}
		at := len(versions)
		for i, other := range versions {
			if other == version {
				return
			}
			if newer(version, other) {
				at = i
				break
			}
		}
		versions = slices.Insert(versions, at, version)
	}
	add(baseline)
	for _, item := range found.releases {
		if !item.publishedAt.IsZero() && now.Sub(item.publishedAt) >= minAge {
			add(item.version)
		}
	}
	return versions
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
