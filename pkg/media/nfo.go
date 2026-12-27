package media

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	filfs "github.com/jerry-tao/fily/pkg/fs"
	"golang.org/x/net/html/charset"
)

type imageRef struct {
	Aspect string `xml:"aspect,attr"`
	Value  string `xml:",chardata"`
}
type nfo struct {
	XMLName    xml.Name
	Title      string `xml:"title"`
	LocalTitle string `xml:"localtitle"`
	Name       string `xml:"name"`
	Original   string `xml:"originaltitle"`
	Year       string `xml:"year"`
	Plot       string `xml:"plot"`
	Rating     string `xml:"rating"`
	Ratings    []struct {
		Value   string `xml:"value"`
		Default bool   `xml:"default,attr"`
	} `xml:"ratings>rating"`
	Aired     string   `xml:"aired"`
	Genres    []string `xml:"genre"`
	Directors []string `xml:"director"`
	Actors    []Actor  `xml:"actor"`
	IDs       []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"uniqueid"`
	IMDB         string     `xml:"imdbid"`
	ShowIMDB     string     `xml:"imdb_id"`
	TMDB         string     `xml:"tmdbid"`
	TVDB         string     `xml:"tvdbid"`
	Season       string     `xml:"season"`
	SeasonNumber string     `xml:"seasonnumber"`
	Episode      string     `xml:"episode"`
	EndEpisode   string     `xml:"episodeend"`
	Thumbs       []imageRef `xml:"thumb"`
	Fanart       string     `xml:"fanart>thumb"`
	ArtPoster    string     `xml:"art>poster"`
	ArtBackdrop  string     `xml:"art>fanart"`
}

func first(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
func number(s string) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || v < 0 {
		return -1
	}
	return v
}
func (n nfo) metadata(fallback string) Metadata {
	ids := map[string]string{}
	for k, v := range map[string]string{"imdb": first(n.IMDB, n.ShowIMDB), "tmdb": n.TMDB, "tvdb": n.TVDB} {
		if v = strings.TrimSpace(v); v != "" {
			ids[k] = v
		}
	}
	for _, v := range n.IDs {
		if v.Type != "" && v.Value != "" {
			ids[strings.ToLower(v.Type)] = strings.TrimSpace(v.Value)
		}
	}
	rating := n.Rating
	for _, r := range n.Ratings {
		if rating == "" || r.Default {
			rating = r.Value
		}
	}
	return Metadata{Title: first(n.Title, n.LocalTitle, n.Name, fallback), Original: n.Original, Year: n.Year, Plot: n.Plot, Rating: rating, Aired: n.Aired, Genres: n.Genres, Directors: n.Directors, Actors: n.Actors, ExternalIDs: ids}
}

func (c *collection) readNFO(rel, expected, owner string) nfo {
	if rel == "" {
		c.issue(owner, "缺少 NFO")
		return nfo{}
	}
	file, err := openRelative(c.root, rel)
	var n nfo
	if err == nil {
		defer file.Close()
		const limit = 8 << 20
		var st os.FileInfo
		st, err = file.Stat()
		if err == nil && st.Size() > limit {
			err = errors.New("文件过大")
		}
		if err == nil {
			decoder := xml.NewDecoder(io.LimitReader(file, limit+1))
			decoder.CharsetReader = charset.NewReaderLabel
			err = decoder.Decode(&n)
			// Some episode sidecars contain several sibling episodedetails records.
			if err == nil && expected == "episodedetails" {
				for {
					var next nfo
					readErr := decoder.Decode(&next)
					if errors.Is(readErr, io.EOF) {
						break
					}
					if readErr != nil {
						err = readErr
						break
					}
					if next.XMLName.Local == expected && next.Season == n.Season && number(next.Episode) > number(n.Episode) && number(next.Episode) > number(n.EndEpisode) {
						n.EndEpisode = next.Episode
					}
				}
			}
			if versionErr := filfs.CheckFileVersion(file.Name(), st); versionErr != nil {
				c.readErr = versionErr
			}
		}
		if err == nil && n.XMLName.Local != expected {
			err = errors.New("条目类型不符")
		}
	}
	if err != nil {
		if errors.Is(err, filfs.ErrFileChanging) || errors.Is(err, os.ErrPermission) {
			c.readErr = err
		}
		c.issue(rel, "无法读取 NFO："+err.Error())
		return nfo{}
	}
	return n
}
func (c *collection) named(dir, name string) string { return c.dirs[dir][strings.ToLower(name)] }

// peekNFORoot returns the XML root tag name of a sidecar NFO (e.g. "movie", "episodedetails")
// without recording scan issues. Used by mixed-content classification.
func (c *collection) peekNFORoot(rel string) string {
	if rel == "" {
		return ""
	}
	file, err := openRelative(c.root, rel)
	if err != nil {
		return ""
	}
	defer file.Close()
	dec := xml.NewDecoder(io.LimitReader(file, 64<<10))
	dec.CharsetReader = charset.NewReaderLabel
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok {
			return strings.ToLower(se.Name.Local)
		}
	}
}
func (c *collection) image(dir string, names ...string) string {
	for _, name := range names {
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".tbn"} {
			if rel := c.named(dir, name+ext); rel != "" {
				return rel
			}
		}
	}
	return ""
}
func (c *collection) linkedImage(dir, ref string) string {
	ref = strings.ReplaceAll(strings.TrimSpace(ref), "\\", "/")
	if ref == "" || strings.Contains(ref, "://") || strings.HasPrefix(ref, "//") {
		return ""
	}
	file := filepath.FromSlash(ref)
	if filepath.IsAbs(file) {
		if !within(c.root, file) {
			return ""
		}
		rel, err := filepath.Rel(c.root, file)
		if err != nil {
			return ""
		}
		ref = filepath.ToSlash(rel)
	} else {
		ref = path.Join(dir, ref)
	}
	if !imageExt(path.Ext(ref)) {
		return ""
	}
	f, err := openRelative(c.root, ref)
	if err != nil {
		return ""
	}
	f.Close()
	return ref
}
func imageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".webp", ".tbn":
		return true
	}
	return false
}
func (c *collection) artwork(v *Item, n nfo, dir, stem string, unique bool) {
	posterRefs := []string{n.ArtPoster}
	backRefs := []string{n.ArtBackdrop, n.Fanart}
	for _, t := range n.Thumbs {
		switch t.Aspect {
		case "fanart", "backdrop":
			backRefs = append(backRefs, t.Value)
		case "", "poster", "thumb":
			posterRefs = append(posterRefs, t.Value)
		}
	}
	for _, r := range posterRefs {
		if v.Poster = c.linkedImage(dir, r); v.Poster != "" {
			break
		}
	}
	for _, r := range backRefs {
		if v.Backdrop = c.linkedImage(dir, r); v.Backdrop != "" {
			break
		}
	}
	if stem != "" {
		names := []string{stem + "-poster", stem + "-cover", stem}
		if v.Kind == "episode" {
			names = []string{stem + "-thumb", stem}
		}
		if v.Poster == "" {
			v.Poster = c.image(dir, names...)
		}
		if v.Backdrop == "" {
			v.Backdrop = c.image(dir, stem+"-fanart", stem+"-backdrop")
		}
	}
	if unique {
		if v.Poster == "" {
			v.Poster = c.image(dir, "poster", "folder", "cover")
		}
		if v.Backdrop == "" {
			v.Backdrop = c.image(dir, "fanart", "backdrop", "background")
		}
	}
}
func keys[V any](m map[string]V) []string {
	r := make([]string, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}
