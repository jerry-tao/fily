package media

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	filfs "github.com/jerry-tao/fily/pkg/fs"
)

type videoCandidate struct {
	rel     string
	size    int64
	modTime int64
}

type collection struct {
	readErr error
	root    string
	source  Source
	dirs    map[string]map[string]string
	videos  map[string][]videoCandidate
	items   map[string]*Item
	issues  map[Issue]bool
}

func ignoredDir(name string) bool {
	switch strings.ToLower(name) {
	case "extras", "trailers", "featurettes", "behind the scenes", "deleted scenes", "extrafanart", "samples":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".trickplay")
}
func videoFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".mkv", ".mp4", ".mov", ".webm", ".m4v", ".avi", ".ts", ".m2ts", ".wmv", ".mpg", ".mpeg", ".rmvb":
	default:
		return false
	}
	stem := strings.ToLower(strings.TrimSuffix(name, path.Ext(name)))
	for _, suffix := range []string{"-trailer", "-sample", "-featurette", "-behindthescenes", "-deleted"} {
		if strings.HasSuffix(stem, suffix) {
			return false
		}
	}
	return true
}
func (c *collection) record(rel string, size int64, modTime int64) {
	dir, name := path.Split(rel)
	dir = path.Clean(dir)
	for _, d := range strings.Split(dir, "/") {
		if d != "." && ignoredDir(d) {
			return
		}
	}
	if strings.HasPrefix(name, ".") {
		return
	}
	ext := strings.ToLower(path.Ext(name))
	if videoFile(name) {
		c.videos[dir] = append(c.videos[dir], videoCandidate{rel, size, modTime})
	} else if ext != ".nfo" && !imageExt(ext) {
		return
	}
	if c.dirs[dir] == nil {
		c.dirs[dir] = map[string]string{}
	}
	c.dirs[dir][strings.ToLower(name)] = rel
}
func (c *collection) issue(rel, reason string) { c.issues[Issue{rel, reason}] = true }
func (c *collection) node(kind, key, rel string) *Item {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s", c.source.ID, kind, key)))
	id := hex.EncodeToString(hash[:16])
	if v := c.items[id]; v != nil {
		return v
	}
	v := &Item{ID: id, SourceID: c.source.ID, Kind: kind, Path: rel, Season: -1, Episode: -1}
	c.items[id] = v
	return v
}
func movieMetadata(n nfo, stem string, parsed ParsedMedia) Metadata {
	m := n.metadata(stem)
	if m.Year == "" && parsed.Year > 0 {
		m.Year = strconv.Itoa(parsed.Year)
	}
	if len(parsed.ExternalIDs) > 0 {
		m.ExternalIDs = mergeExternalIDs(parsed.ExternalIDs, m.ExternalIDs)
	}
	return m
}

// Menus and extras are also M2TS clips. Use the largest clip as a single-file
// approximation of the feature, with a stable tie-break across index orders.
func (c *collection) collectBluRay(dir string, videos []videoCandidate) []videoCandidate {
	bdmv := path.Dir(dir)
	if !strings.EqualFold(path.Base(dir), "STREAM") || !strings.EqualFold(path.Base(bdmv), "BDMV") {
		return videos
	}
	var main videoCandidate
	var other []videoCandidate
	for _, clip := range videos {
		if !strings.EqualFold(path.Ext(clip.rel), ".m2ts") {
			other = append(other, clip)
			continue
		}
		if main.rel == "" || clip.size > main.size || (clip.size == main.size && clip.rel < main.rel) {
			main = clip
		}
	}
	if main.rel != "" {
		c.bluRayMovie(bdmv, main)
	}
	return other
}

func (c *collection) bluRayMovie(bdmv string, main videoCandidate) {
	rel := main.rel
	disc := path.Dir(bdmv)
	stem := path.Base(disc)
	if disc == "." {
		stem = filepath.Base(c.root)
	}
	v := c.node("movie", rel, rel)
	v.AddedAt = main.modTime
	// A generic movie.nfo or poster can belong to a loose film beside the disc.
	unique := len(c.videos[disc]) == 0
	fallback := c.named(disc, stem+".nfo")
	if fallback == "" && unique {
		fallback = c.named(disc, "movie.nfo")
	}
	index := c.named(bdmv, "index.nfo")
	v.NFO = cmp.Or(index, fallback)
	n := c.readNFO(v.NFO, "movie", rel)
	if index != "" && fallback != "" && n.XMLName.Local == "" {
		v.NFO = fallback
		n = c.readNFO(fallback, "movie", rel)
	}
	v.Metadata = movieMetadata(n, stem, ParseMediaPath("movie", rel, filepath.Base(c.root)))
	if index != "" && v.NFO == index {
		c.artwork(v, n, bdmv, "index", true)
		n = nfo{}
	}
	c.artwork(v, n, disc, stem, unique)
}

func (c *collection) movies(dir string) {
	videos := c.collectBluRay(dir, c.videos[dir])
	c.moviesFrom(dir, videos, false)
}

func (c *collection) moviesFrom(dir string, videos []videoCandidate, sharedDir bool) {
	if len(videos) == 0 {
		return
	}
	single := len(videos) == 1 && !sharedDir
	generic := c.named(dir, "movie.nfo")
	if !single {
		if generic != "" && !sharedDir {
			c.issue(generic, "多部电影共用目录，通用 NFO 归属不明")
		}
		if !sharedDir {
			for _, name := range []string{"poster", "folder", "cover", "fanart", "backdrop"} {
				if image := c.image(dir, name); image != "" {
					c.issue(image, "多部电影共用目录，图片归属不明")
				}
			}
		}
	}
	for _, video := range videos {
		rel := video.rel
		stem := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
		v := c.node("movie", rel, rel)
		v.AddedAt = video.modTime
		v.NFO = c.named(dir, stem+".nfo")
		if !single && v.NFO == generic {
			v.NFO = ""
		}
		if v.NFO == "" && single {
			v.NFO = generic
		}
		n := c.readNFO(v.NFO, "movie", rel)
		v.Metadata = movieMetadata(n, stem, ParseMediaPath("movie", rel, filepath.Base(c.root)))
		c.artwork(v, n, dir, stem, single)
	}
}

func (c *collection) hasShowAncestor(dir string) bool {
	for d := dir; ; d = path.Dir(d) {
		if c.named(d, "tvshow.nfo") != "" {
			return true
		}
		if d == "." {
			break
		}
	}
	if c.named(dir, "season.nfo") != "" {
		return true
	}
	if _, ok := isDedicatedSeasonDir(path.Base(dir)); ok {
		return true
	}
	return false
}

// mixed classifies files inside a mixed movie+show directory without moving or renaming files.
func (c *collection) mixed(dir string) {
	videos := c.collectBluRay(dir, c.videos[dir])
	if len(videos) == 0 {
		return
	}
	if c.hasShowAncestor(dir) {
		c.episodesFrom(dir, videos, false)
		return
	}
	var movieVideos, epVideos []videoCandidate
	for _, video := range videos {
		stem := strings.TrimSuffix(path.Base(video.rel), path.Ext(video.rel))
		rootTag := c.peekNFORoot(c.named(dir, stem+".nfo"))
		switch {
		case rootTag == "episodedetails":
			epVideos = append(epVideos, video)
		case rootTag == "movie":
			movieVideos = append(movieVideos, video)
		case hasStrongEpisodeSignal(stem):
			epVideos = append(epVideos, video)
		default:
			movieVideos = append(movieVideos, video)
		}
	}
	mixedFolder := len(movieVideos) > 0 && len(epVideos) > 0
	if len(movieVideos) > 0 {
		c.moviesFrom(dir, movieVideos, mixedFolder)
	}
	if len(epVideos) > 0 {
		c.episodesFrom(dir, epVideos, mixedFolder)
	}
}
func (c *collection) showFolder(dir string) string {
	for d := dir; ; d = path.Dir(d) {
		if c.named(d, "tvshow.nfo") != "" {
			return d
		}
		if d == "." {
			break
		}
	}
	if c.named(dir, "season.nfo") != "" {
		return path.Dir(dir)
	}
	if _, ok := isDedicatedSeasonDir(path.Base(dir)); ok {
		return path.Dir(dir)
	}
	return dir
}
func (c *collection) episodes(dir string) {
	c.episodesFrom(dir, c.videos[dir], false)
}

func (c *collection) episodesFrom(dir string, videos []videoCandidate, mixedWithMovies bool) {
	if len(videos) == 0 {
		return
	}
	showDir := c.showFolder(dir)
	dedicated := c.named(showDir, "tvshow.nfo") != "" || c.named(dir, "season.nfo") != ""
	if !dedicated {
		if _, ok := isDedicatedSeasonDir(path.Base(dir)); ok {
			dedicated = true
		}
	}

	// Detect flat multi-show directory (or episodes mixed with movies in one folder):
	// group episodes into virtual shows by parsed show title instead of merging them under the folder name.
	virtualGroups := map[string]string{}
	videoGroupKeys := make([]string, len(videos))
	if !dedicated {
		for i, video := range videos {
			stem := strings.TrimSuffix(path.Base(video.rel), path.Ext(video.rel))
			parsed := parseVideoName(stem, "episode")
			if parsed.Title != "" {
				if gk := normalizeShowGroupKey(parsed.Title); gk != "" {
					videoGroupKeys[i] = gk
					if _, exists := virtualGroups[gk]; !exists {
						virtualGroups[gk] = parsed.Title
					}
				}
			}
		}
	}
	hasNamedShowSidecar := false
	if !dedicated && len(virtualGroups) == 1 {
		for _, displayTitle := range virtualGroups {
			prefix := sanitizeSidecarPrefix(displayTitle)
			if c.named(showDir, prefix+".tvshow.nfo") != "" {
				hasNamedShowSidecar = true
				break
			}
		}
	}
	useVirtual := !dedicated && (len(virtualGroups) >= 2 || (mixedWithMovies && len(virtualGroups) >= 1) || hasNamedShowSidecar)

	seasonFile := c.named(dir, "season.nfo")
	var seasonNFO nfo
	if seasonFile != "" && !useVirtual {
		seasonNFO = c.readNFO(seasonFile, "season", dir)
	}

	for i, video := range videos {
		rel := video.rel
		stem := strings.TrimSuffix(path.Base(rel), path.Ext(rel))

		var show *Item
		var showKey string
		if useVirtual && videoGroupKeys[i] != "" {
			gk := videoGroupKeys[i]
			displayTitle := virtualGroups[gk]
			showKey = showDir + "#show:" + gk
			show = c.node("show", showKey, showDir)
			show.Virtual = true
			if show.Title == "" {
				prefix := sanitizeSidecarPrefix(displayTitle)
				show.NFO = c.named(showDir, prefix+".tvshow.nfo")
				n := c.readNFO(show.NFO, "tvshow", showDir)
				show.Metadata = n.metadata(displayTitle)
				parsed := parseVideoName(stem, "episode")
				if show.Year == "" && parsed.Year > 0 {
					show.Year = strconv.Itoa(parsed.Year)
				}
				if len(parsed.ExternalIDs) > 0 {
					show.ExternalIDs = mergeExternalIDs(parsed.ExternalIDs, show.ExternalIDs)
				}
				c.artwork(show, n, showDir, prefix, false)
			}
		} else {
			showKey = showDir
			show = c.node("show", showDir, showDir)
			if show.Title == "" {
				show.NFO = c.named(showDir, "tvshow.nfo")
				n := c.readNFO(show.NFO, "tvshow", showDir)
				name := path.Base(showDir)
				if showDir == "." {
					name = filepath.Base(c.root)
				}
				show.Metadata = n.metadata(name)
				showParsed := parseVideoName(name, "show")
				if show.Year == "" && showParsed.Year > 0 {
					show.Year = strconv.Itoa(showParsed.Year)
				}
				if len(showParsed.ExternalIDs) > 0 {
					show.ExternalIDs = mergeExternalIDs(showParsed.ExternalIDs, show.ExternalIDs)
				}
				c.artwork(show, n, showDir, "", !mixedWithMovies)
			}
		}

		v := c.node("episode", rel, rel)
		v.AddedAt = video.modTime
		if video.modTime > show.AddedAt {
			show.AddedAt = video.modTime
		}
		v.ShowID = show.ID
		v.NFO = c.named(dir, stem+".nfo")
		n := c.readNFO(v.NFO, "episodedetails", rel)
		v.Metadata = n.metadata(stem)
		v.Season, v.Episode = number(n.Season), number(n.Episode)
		ss, ep, last, _ := parseEpisodeNumbers(stem)
		if ss >= 0 || ep >= 0 {
			if (ss >= 0 && v.Season >= 0 && v.Season != ss) || (ep >= 0 && v.Episode >= 0 && v.Episode != ep) {
				c.issue(rel, "NFO 与文件名的季集编号冲突，已采用 NFO")
			}
			if v.Season < 0 && ss >= 0 {
				v.Season = ss
			}
			if v.Episode < 0 && ep >= 0 {
				v.Episode = ep
			}
			if v.Episode == ep && last > ep {
				v.EndEpisode = last
			}
		}
		if v.Season < 0 {
			v.Season = number(first(seasonNFO.SeasonNumber, seasonNFO.Season))
		}
		if v.Season < 0 {
			if dirSeason, ok := extractSeasonFromDir(path.Base(dir)); ok {
				v.Season = dirSeason
			}
		}
		if v.Episode >= 0 && v.Season < 0 {
			v.Season = 1
		}
		if end := number(n.EndEpisode); end > v.Episode && end > 0 {
			v.EndEpisode = end
		}
		if v.Season < 0 || v.Episode < 0 {
			c.issue(rel, "无法确定季集编号")
			v.Season = -1
		}
		season := c.node("season", showKey+"/"+strconv.Itoa(v.Season), dir)
		if video.modTime > season.AddedAt {
			season.AddedAt = video.modTime
		}
		if season.Title == "" {
			season.ShowID, season.Season = show.ID, v.Season
			title := fmt.Sprintf("第 %d 季", v.Season)
			if v.Season == 0 {
				title = "特别篇"
			} else if v.Season < 0 {
				title = "待归类"
			}
			sn := seasonNFO
			if !useVirtual {
				season.NFO = seasonFile
			}
			if declared := number(first(sn.SeasonNumber, sn.Season)); declared >= 0 && declared != v.Season {
				sn = nfo{}
				season.NFO = ""
			}
			season.Metadata = sn.metadata(title)
			season.GeneratedTitle = first(sn.Title, sn.LocalTitle, sn.Name) == ""
			c.artwork(season, sn, dir, "", dir != showDir && !useVirtual)
			if season.Poster == "" {
				if show.Virtual {
					prefix := sanitizeSidecarPrefix(show.Title)
					season.Poster = c.image(showDir, fmt.Sprintf("%s-season%02d-poster", prefix, v.Season))
				} else {
					season.Poster = c.image(showDir, fmt.Sprintf("season%02d-poster", v.Season))
				}
			}
		}
		c.artwork(v, n, dir, stem, false)
	}
}

func (s *Service) scan(ctx context.Context, src Source, scopes map[string]bool, run *db.TaskRun) error {
	root, err := s.root(src)
	if err != nil {
		return err
	}
	committed := false
	c := collection{root: root, source: src, dirs: map[string]map[string]string{}, videos: map[string][]videoCandidate{}, items: map[string]*Item{}, issues: map[Issue]bool{}}
	// A disc at the source root may have artwork and movie.nfo outside BDMV.
	if src.Kind == "movie" || src.Kind == "mixed" {
		for scope := range scopes {
			if strings.EqualFold(scope, "BDMV") {
				scopes = nil
				break
			}
		}
	}
	// A source can itself be one series, in which case its seasons share a parent.
	if (src.Kind == "show" || src.Kind == "mixed") && scopes != nil {
		var rootShow bool
		if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM items WHERE source=? AND kind='show' AND path='.')", src.ID).Scan(&rootShow); err != nil {
			return err
		}
		if rootShow {
			scopes = nil
		}
		for scope := range scopes {
			if _, ok := isDedicatedSeasonDir(scope); ok {
				scopes = nil
				break
			}
		}
	}
	if src.BucketID != 0 {
		if err = s.collectIndex(ctx, &c, scopes); err != nil {
			return err
		}
	} else {
		s.mu.Lock()
		previous := s.snapshots[src.ID]
		s.mu.Unlock()
		var current directorySnapshot
		current, scopes, err = c.walk(ctx, previous)
		if err != nil {
			return err
		}
		// Publish the snapshot only after its rows have committed successfully.
		defer func() {
			if committed {
				s.mu.Lock()
				s.snapshots[src.ID] = current
				s.mu.Unlock()
			}
		}()
	}
	for _, dir := range keys(c.videos) {
		group, _, _ := strings.Cut(dir, "/")
		if scopes != nil && !scopes[group] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		switch src.Kind {
		case "movie":
			c.movies(dir)
		case "mixed":
			c.mixed(dir)
		default:
			c.episodes(dir)
		}
	}
	if c.readErr != nil {
		return c.readErr
	}
	if _, err = s.root(src); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Keep stable item rows (and cached posters) across scans. The temporary
	// membership set belongs to this transaction's SQLite connection.
	if _, err = tx.Exec("CREATE TEMP TABLE IF NOT EXISTS media_scan_ids(id TEXT PRIMARY KEY); DELETE FROM media_scan_ids"); err != nil {
		return err
	}
	clearScope := func(query string) error {
		if scopes == nil {
			_, err := tx.Exec(query, src.ID)
			return err
		}
		for scope := range scopes {
			if _, err := tx.Exec(query+" AND scope=?", src.ID, scope); err != nil {
				return err
			}
		}
		return nil
	}
	if err = clearScope("DELETE FROM issues WHERE source=?"); err != nil {
		return err
	}
	for _, v := range c.items {
		payload, err := json.Marshal(v)
		if err != nil {
			return err
		}
		scope, _, _ := strings.Cut(v.Path, "/")
		if _, err = tx.Exec("INSERT INTO media_scan_ids(id) VALUES(?)", v.ID); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO items(id,source,scope,kind,title,original,path,show_id,data,added_at) VALUES(?,?,?,?,?,?,?,?,?,?)
   ON CONFLICT(id) DO UPDATE SET scope=excluded.scope,title=excluded.title,original=excluded.original,
   path=excluded.path,show_id=excluded.show_id,data=excluded.data,added_at=excluded.added_at WHERE items.data<>excluded.data OR items.added_at<>excluded.added_at`, v.ID, src.ID, scope, v.Kind, v.Title, v.Original, v.Path, v.ShowID, string(payload), v.AddedAt)
		if err != nil {
			return err
		}
	}
	if err = clearScope("DELETE FROM items WHERE source=? AND id NOT IN (SELECT id FROM media_scan_ids)"); err != nil {
		return err
	}
	for v := range c.issues {
		scope, _, _ := strings.Cut(v.Path, "/")
		if _, err = tx.Exec("INSERT INTO issues(source,scope,path,reason) VALUES(?,?,?,?)", src.ID, scope, v.Path, v.Reason); err != nil {
			return err
		}
	}
	err = tx.Commit()
	committed = err == nil
	if committed {
		s.warmPosters(ctx, root, c.items)
		if _, err = s.db.Exec("UPDATE sources SET scanned=?,state='ready',message='' WHERE id=?", time.Now().UTC().Format(time.RFC3339Nano), src.ID); err != nil {
			return err
		}
		run.Summary = fmt.Sprintf("「%s」更新了 %d 个媒体条目，%d 条提示。", src.Name, len(c.items), len(c.issues))
		if len(c.issues) > 0 {
			run.Status = db.TaskWarning
		}
		s.wakeAutoScrape()
	}
	return err
}

func (s *Service) warmPosters(ctx context.Context, root string, items map[string]*Item) {
	for _, item := range items {
		if item.Poster == "" || ctx.Err() != nil {
			continue
		}
		file, err := openRelative(root, item.Poster)
		if err != nil {
			continue
		}
		info, err := file.Stat()
		if err == nil {
			_, err = s.Poster(ctx, item.ID, file, info)
		}
		file.Close()
		if err != nil {
			continue
		}
	}
}

func (s *Service) collectIndex(ctx context.Context, c *collection, scopes map[string]bool) error {
	prefix := path.Join("/", c.source.Path)
	targets := keys(scopes)
	if scopes == nil {
		targets = []string{""}
	}
	for _, scope := range targets {
		key := path.Join(prefix, scope)
		var rows []*db.File
		var err error
		if key == "/" {
			rows, err = s.buckets.IndexedFiles(c.source.BucketID)
		} else {
			rows, err = s.buckets.IndexedSubtree(c.source.BucketID, key)
		}
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if row.IsDir || !row.Mod.IsRegular() {
				continue
			}
			rel := strings.TrimPrefix(row.Path, strings.TrimRight(prefix, "/")+"/")
			c.record(rel, row.Size, row.ModTime.Unix())
		}
	}
	return nil
}

// Directory signatures contain names and file metadata, never video payloads.
type directorySnapshot struct {
	identity   string
	groups     map[string]string
	artwork    string
	sharedShow bool
}

func (current directorySnapshot) changed(previous directorySnapshot) map[string]bool {
	if previous.identity != current.identity || previous.artwork != current.artwork {
		return nil
	}
	changed := map[string]bool{}
	for group, value := range current.groups {
		if previous.groups[group] != value {
			changed[group] = true
		}
	}
	for group := range previous.groups {
		if _, ok := current.groups[group]; !ok {
			changed[group] = true
		}
	}
	if changed["."] || (len(changed) > 0 && (previous.sharedShow || current.sharedShow)) {
		return nil
	}
	return changed
}
func (c *collection) walk(ctx context.Context, previous directorySnapshot) (directorySnapshot, map[string]bool, error) {
	versions := map[string]os.FileInfo{}
	current := directorySnapshot{identity: c.source.identity, groups: map[string]string{}}
	digests := map[string]hash.Hash{}
	artwork := sha256.New()
	err := filepath.WalkDir(c.root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if name != c.root && ignoredDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		video := videoFile(d.Name())
		if !video && ext != ".nfo" && !imageExt(ext) {
			return nil
		}
		local, err := filepath.Rel(c.root, name)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(local)
		info, err := d.Info()
		if err != nil {
			return err
		}
		c.record(rel, info.Size(), info.ModTime().Unix())
		group, _, nested := strings.Cut(rel, "/")
		if !nested {
			group = "."
		}
		if digests[group] == nil {
			digests[group] = sha256.New()
		}
		fmt.Fprintf(digests[group], "%q/%d/%d/%d;", rel, info.Size(), info.ModTime().UnixNano(), info.Mode())
		if imageExt(ext) {
			fmt.Fprintf(artwork, "%q;", rel)
		} else {
			versions[rel] = info
		}
		return nil
	})
	if err != nil {
		return current, nil, err
	}
	current.artwork = hex.EncodeToString(artwork.Sum(nil))
	for key, h := range digests {
		current.groups[key] = hex.EncodeToString(h.Sum(nil))
	}
	if c.source.Kind == "show" || c.source.Kind == "mixed" {
		for dir := range c.videos {
			if c.showFolder(dir) == "." {
				current.sharedShow = true
				break
			}
		}
	}
	changed := current.changed(previous)
	for rel := range versions {
		group, _, nested := strings.Cut(rel, "/")
		if !nested {
			group = "."
		}
		if changed != nil && !changed[group] {
			delete(versions, rel)
		}
	}
	if len(versions) > 0 {
		select {
		case <-ctx.Done():
			return current, nil, ctx.Err()
		case <-time.After(filfs.FileQuietPeriod):
		}
		for rel, version := range versions {
			if err := ctx.Err(); err != nil {
				return current, nil, err
			}
			filename := filepath.Join(c.root, filepath.FromSlash(rel))
			var err error
			if runtime.GOOS == "windows" {
				var f *os.File
				f, err = filfs.OpenFileVersion(filename, version)
				if err == nil {
					err = f.Close()
				}
			} else {
				err = filfs.CheckFileVersion(filename, version)
			}
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					err = filfs.ErrFileChanging
				}
				return current, nil, err
			}
		}
	}
	return current, changed, nil
}
