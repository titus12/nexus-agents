package sourceindex

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	defaultMaxFileSizeKB = 512
	defaultMaxFiles      = 3000
)

var sourceExtensions = map[string]bool{
	".go":       true,
	".cs":       true,
	".md":       true,
	".markdown": true,
}

var excludedDirectoryNames = map[string]bool{
	"knowledgebase": true,
	"openwiki":      true,
	"graphify-out":  true,
	"library":       true,
	"temp":          true,
	"packages":      true,
	".git":          true,
	".svn":          true,
	".hg":           true,
	"node_modules":  true,
	"bin":           true,
	"obj":           true,
	"logs":          true,
	"usersettings":  true,
	"build":         true,
	"builds":        true,
	".vs":           true,
	".idea":         true,
	"dist":          true,
	"vendor":        true,
	".cache":        true,
	"coverage":      true,
}

type scannedFile struct {
	Relative string
	Absolute string
	Size     int64
	ModTime  int64
}

func normalizeOptions(options Options) Options {
	if options.MaxFileSizeKB <= 0 {
		options.MaxFileSizeKB = defaultMaxFileSizeKB
	}
	if options.MaxFiles <= 0 {
		options.MaxFiles = defaultMaxFiles
	}
	return options
}

func isSourceExtension(extension string) bool {
	return sourceExtensions[strings.ToLower(extension)]
}

func scanSourceFiles(root string, options Options) ([]scannedFile, bool, error) {
	options = normalizeOptions(options)
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}
	limitBytes := int64(options.MaxFileSizeKB) * 1024
	files := make([]scannedFile, 0, 256)
	err = filepath.WalkDir(absoluteRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if current == absoluteRoot {
				return nil
			}
			if excludedDirectoryNames[strings.ToLower(entry.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !isSourceExtension(filepath.Ext(entry.Name())) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > limitBytes {
			return nil
		}
		relative, err := filepath.Rel(absoluteRoot, current)
		if err != nil {
			return err
		}
		files = append(files, scannedFile{
			Relative: filepath.ToSlash(relative),
			Absolute: current,
			Size:     info.Size(),
			ModTime:  info.ModTime().UnixNano(),
		})
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	sort.Slice(files, func(left, right int) bool { return files[left].Relative < files[right].Relative })
	truncated := false
	if len(files) > options.MaxFiles {
		files = files[:options.MaxFiles]
		truncated = true
	}
	return files, truncated, nil
}

// ScanFiles returns the same candidate file set the raw index would scan for
// the given options. The knowledge map uses it so generation and the write
// gate accept exactly the files retrieval can see.
func ScanFiles(root string, options Options) ([]string, bool, error) {
	files, truncated, err := scanSourceFiles(root, options)
	if err != nil {
		return nil, false, err
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Relative)
	}
	return paths, truncated, nil
}
