package types

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	WordPressActionArchiveSubsite   WordPressAction     = "archive_subsite"
	WordPressActionUnarchiveSubsite WordPressAction     = "unarchive_subsite"
	WordPressTargetSubsite          WordPressTargetType = "subsite"
	MaxWordPressNetworkSites                            = 100
)

// A fixed numeric blog ID plus its current subdirectory avoids acting on a
// renamed or recycled target after the recovery backup has been prepared.
type WordPressSubsite struct {
	ID       int64  `json:"id"`
	Path     string `json:"path"`
	Archived bool   `json:"archived"`
}

func (a WordPressAction) SubsiteAction() bool {
	return a == WordPressActionArchiveSubsite || a == WordPressActionUnarchiveSubsite
}

var subsiteSlug = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (s WordPressSubsite) Target() string {
	slug := strings.Trim(s.Path, "/")
	if s.ID <= 1 || s.Path != "/"+slug+"/" || !subsiteSlug.MatchString(slug) {
		return ""
	}
	return strconv.FormatInt(s.ID, 10) + "." + slug
}

func ValidWordPressSubsiteTarget(target string) bool {
	id, slug, ok := strings.Cut(target, ".")
	n, err := strconv.ParseInt(id, 10, 64)
	return ok && err == nil && n > 1 && strconv.FormatInt(n, 10) == id && subsiteSlug.MatchString(slug)
}

func (i WordPressInventory) Subsite(target string) (WordPressSubsite, bool) {
	if !i.Multisite || !ValidWordPressSubsiteTarget(target) {
		return WordPressSubsite{}, false
	}
	for _, s := range i.Sites {
		if s.Target() == target {
			return s, true
		}
	}
	return WordPressSubsite{}, false
}
