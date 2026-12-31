package ya

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"ya-music/ya/model"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var filenameFold = cases.Fold()

// Compare sanitized names without changing the spelling used on disk.
func filenameKey(name string) string {
	folded := filenameFold.String(norm.NFC.String(name))
	// Folding maps İ to i plus a combining dot. Keep the previous match with plain i too.
	return norm.NFC.String(strings.ReplaceAll(folded, "i\u0307", "i"))
}

// TrackFilenameSuffixes reserves natural names first, then disambiguates
// collisions in source order. Nil entries represent skipped queue rows.
func TrackFilenameSuffixes(tracks []*model.Track) []string {
	groups := make(map[string][]int, len(tracks))
	for i, track := range tracks {
		if track == nil {
			continue
		}
		key := filenameKey(TrackFilenameKey(*track))
		groups[key] = append(groups[key], i)
	}
	suffixes := make([]string, len(tracks))
	for key, group := range groups {
		if len(group) < 2 {
			continue
		}
		// CLI batches can include multiple occurrences of one ID.
		first := tracks[group[0]].ID
		if first != "" && !slices.ContainsFunc(group, func(pos int) bool { return tracks[pos].ID != first }) {
			continue
		}
		for i, pos := range group {
			id := tracks[pos].ID.String()
			if _, err := strconv.ParseUint(id, 10, 64); err != nil {
				id = fmt.Sprintf("row-%d", i+1)
			}
			suffix := "[" + id + "]"
			for n := 2; groups[filenameKey(key+" "+suffix)] != nil; n++ {
				suffix = fmt.Sprintf("[%s-%d]", id, n)
			}
			suffixes[pos] = suffix
		}
	}
	return suffixes
}
