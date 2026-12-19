package fs

import (
	"fmt"
	"os"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

type duplicateScan struct {
	database db.Database
	buckets  map[int]*db.Bucket
	skipped  int
}

// ScanDuplicates fills missing hashes only for same-size candidates before publishing the report.
func ScanDuplicates(database db.Database) error {
	scan := duplicateScan{database: database, buckets: make(map[int]*db.Bucket)}
	buckets, err := db.ListBucketConfigsLookup(database)
	if err != nil {
		return err
	}
	for _, b := range buckets {
		scan.buckets[b.ID] = b
	}
	files, err := database.Duplicates().Candidates()
	if err != nil {
		return err
	}
	for len(files) > 0 {
		end := 1
		for end < len(files) && files[end].Size == files[0].Size {
			end++
		}
		if err := scan.checkSize(files[:end]); err != nil {
			return err
		}
		files = files[end:]
	}
	return database.Duplicates().PublishReport(scan.skipped)
}

func (s *duplicateScan) read(file *db.File, sample bool) ([]byte, error) {
	path, info, err := IndexedRegularPath(s.buckets[file.BucketID], file)
	if err != nil {
		return nil, err
	}
	return readFileVersion(path, info, sample)
}

// IndexedRegularPath checks the bucket identity, path and indexed file version before a scan reads it.
func IndexedRegularPath(b *db.Bucket, file *db.File) (string, os.FileInfo, error) {
	if b == nil || b.ID != file.BucketID {
		return "", nil, errDuplicateChanged
	}
	path, err := resolveDuplicatePath(&dbb{bucket: b}, file.Path, b.MarkerID)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != file.Size || !info.ModTime().Equal(file.ModTime) {
		return "", nil, errDuplicateChanged
	}
	return path, info, nil
}

// Count available samples and remember any full hashes we could not sample.
// Those hashes can still match a new file by its complete digest.
func (s *duplicateScan) sampleGroup(files []db.DuplicateCandidate) (map[string]int, bool, error) {
	counts := make(map[string]int)
	knownWithoutSample := false
	for i := range files {
		f := &files[i]
		if len(f.Sample) == 0 {
			sum, err := s.read(&f.File, true)
			if err != nil {
				log.Warnf("sample bucket %d %s: %v", f.BucketID, f.Path, err)
				if len(f.Checksum) == 8 {
					knownWithoutSample = true
				} else {
					s.skipped++
				}
				continue
			}
			if err := s.database.Duplicates().SaveSample(&f.File, sum); err != nil {
				return nil, false, err
			}
			f.Sample = sum
		}
		counts[string(f.Sample)]++
	}
	return counts, knownWithoutSample, nil
}

func (s *duplicateScan) checkSize(files []db.DuplicateCandidate) error {
	var counts map[string]int
	var knownWithoutSample bool
	if files[0].Size > 3*sampleBlock {
		var err error
		counts, knownWithoutSample, err = s.sampleGroup(files)
		if err != nil {
			return err
		}
	}
	for i := range files {
		f := &files[i]
		if len(f.Checksum) == 8 {
			continue
		}
		if counts != nil && (len(f.Sample) == 0 || (!knownWithoutSample && counts[string(f.Sample)] < 2)) {
			continue
		}
		sum, err := s.read(&f.File, false)
		if err != nil {
			log.Warnf("hash bucket %d %s: %v", f.BucketID, f.Path, err)
			s.skipped++
			continue
		}
		if err := s.database.SaveFileChecksum(&f.File, sum); err != nil {
			return fmt.Errorf("cache checksum for %s: %w", f.Path, err)
		}
	}
	return nil
}
