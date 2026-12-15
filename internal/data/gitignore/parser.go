package gitignore

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	ignore "github.com/sabhiram/go-gitignore"
)

type ignoreLayer struct {
	dir     string
	ignorer *ignore.GitIgnore
	// fileIgnorer omits directory-only patterns, which never match a file.
	fileIgnorer *ignore.GitIgnore
	negated     map[int]bool
}

// Parser handles .gitignore pattern matching.
type Parser struct {
	rootPath   string
	layers     []ignoreLayer
	loadedDirs map[string]bool
}

// NewParser creates a parser with repository rules from the root through rootPath.
func NewParser(rootPath string) (*Parser, error) {
	absPath, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, err
	}

	repositoryRoot, err := findRepositoryRoot(absPath)
	if err != nil {
		return nil, err
	}

	parser := &Parser{
		rootPath:   repositoryRoot,
		loadedDirs: make(map[string]bool),
	}

	directories := []string{repositoryRoot}
	if repositoryRoot != absPath {
		relPath, err := filepath.Rel(repositoryRoot, absPath)
		if err != nil {
			return nil, err
		}
		current := repositoryRoot
		for _, part := range strings.Split(relPath, string(filepath.Separator)) {
			current = filepath.Join(current, part)
			directories = append(directories, current)
		}
	}

	for _, dir := range directories {
		if err := parser.LoadDir(dir); err != nil {
			return nil, err
		}
	}

	return parser, nil
}

func findRepositoryRoot(searchedPath string) (string, error) {
	for current := searchedPath; ; current = filepath.Dir(current) {
		gitPath := filepath.Join(current, ".git")
		if _, err := os.Lstat(gitPath); err == nil {
			return current, nil
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("inspect %s: %w", gitPath, err)
		}

		parent := filepath.Dir(current)
		if parent == current {
			return searchedPath, nil
		}
	}
}

// LoadDir adds the ignore rules in dir, with deeper rules taking precedence.
func (p *Parser) LoadDir(dir string) error {
	absPath, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if p.loadedDirs[absPath] {
		return nil
	}

	gitignorePath := filepath.Join(absPath, ".gitignore")
	if _, err := os.Lstat(gitignorePath); err != nil {
		if os.IsNotExist(err) {
			p.loadedDirs[absPath] = true
			return nil
		}
		return fmt.Errorf("inspect %s: %w", gitignorePath, err)
	}

	contents, err := os.ReadFile(gitignorePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", gitignorePath, err)
	}

	lines := strings.Split(string(contents), "\n")
	fileLines := make([]string, len(lines))
	negated := make(map[int]bool)
	for i, line := range lines {
		trimmed := strings.Trim(line, " ")
		if strings.HasPrefix(trimmed, "!") {
			lines[i] = strings.TrimPrefix(trimmed, "!")
			negated[i+1] = true
		}
		// Blank rather than drop, so line numbers stay aligned with negated.
		if !strings.HasSuffix(strings.TrimSpace(lines[i]), "/") {
			fileLines[i] = lines[i]
		}
	}

	p.layers = append(p.layers, ignoreLayer{
		dir:         absPath,
		ignorer:     ignore.CompileIgnoreLines(lines...),
		fileIgnorer: ignore.CompileIgnoreLines(fileLines...),
		negated:     negated,
	})
	p.loadedDirs[absPath] = true
	return nil
}

// EnterDir adds the ignore rules in dir as a walk enters it. A directory the
// rules already ignore adds none: git never enters it, so its .gitignore is
// not read and cannot fail the walk.
func (p *Parser) EnterDir(dir string) error {
	if p.IsIgnored(dir) {
		return nil
	}
	return p.LoadDir(dir)
}

// IsIgnored checks if the given path should be ignored.
func (p *Parser) IsIgnored(path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}

	// Anything inside an ignored directory is ignored, whatever later
	// patterns say about the path itself: git never descends there.
	if relPath, err := filepath.Rel(p.rootPath, absPath); err == nil && !isOutside(relPath) {
		dir := p.rootPath
		parts := strings.Split(relPath, string(filepath.Separator))
		for _, part := range parts[:len(parts)-1] {
			dir = filepath.Join(dir, part)
			if p.isIgnoredAs(dir, true) {
				return true
			}
		}
	}

	// A path that cannot be inspected keeps directory patterns in play, as before.
	isDir := true
	if info, err := os.Lstat(absPath); err == nil {
		isDir = info.IsDir()
	}
	return p.isIgnoredAs(absPath, isDir)
}

func (p *Parser) isIgnoredAs(absPath string, isDir bool) bool {
	ignored := false
	for _, layer := range p.layers {
		relPath, err := filepath.Rel(layer.dir, absPath)
		if err != nil || relPath == "." || isOutside(relPath) {
			continue
		}
		if matched, layerIgnored := layer.matches(relPath, isDir); matched {
			ignored = layerIgnored
		}
	}
	return ignored
}

func isOutside(relPath string) bool {
	return relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator))
}

func (l ignoreLayer) matches(relPath string, isDir bool) (bool, bool) {
	ignorer, candidates := l.fileIgnorer, []string{relPath}
	if isDir {
		ignorer, candidates = l.ignorer, []string{relPath, relPath + "/"}
	}

	lineNumber := 0
	ignored := false
	for i, candidate := range candidates {
		_, pattern := ignorer.MatchesPathHow(candidate)
		if pattern != nil {
			line := strings.TrimSpace(pattern.Line)
			// X/* ignores X's immediate children, not X itself. The library
			// reaches X through the synthetic X/ spelling with an empty *.
			if isDir && i == 1 && strings.HasSuffix(line, "/*") {
				continue
			}
			// X/** ignores everything below X, not X itself. Check the
			// prefix so a child such as X/sub stays ignored, including for a
			// leading **/ pattern whose owner can occur at any depth.
			if isDir && strings.HasSuffix(line, "/**") && contentsOwnerMatch(strings.TrimSuffix(line, "/**"), filepath.ToSlash(relPath)) {
				continue
			}
			// The library lets X/* match deeper descendants such as X/sub/a.
			// Git's single star does not cross the slash; the ancestor walk
			// handles X/sub, and a negation can re-include it and its files.
			if !isDir && strings.HasSuffix(line, "/*") && !ignoreGlobMatch(line, filepath.ToSlash(relPath)) {
				continue
			}
		}
		if pattern != nil && pattern.LineNo >= lineNumber {
			lineNumber = pattern.LineNo
			ignored = !l.negated[lineNumber]
		}
	}
	return lineNumber > 0, ignored
}

func ignoreGlobMatch(pattern, relPath string) bool {
	matched, err := path.Match(strings.TrimPrefix(pattern, "/"), relPath)
	return err == nil && matched
}

// contentsOwnerMatch reports whether relPath is the directory whose contents a
// trailing /** addresses. A leading **/ may consume any number of directories.
func contentsOwnerMatch(prefix, relPath string) bool {
	prefix = strings.TrimPrefix(prefix, "/")
	if ignoreGlobMatch(prefix, relPath) {
		return true
	}
	if rest, ok := strings.CutPrefix(prefix, "**/"); ok {
		parts := strings.Split(relPath, "/")
		for i := 1; i < len(parts); i++ {
			if ignoreGlobMatch(rest, strings.Join(parts[i:], "/")) {
				return true
			}
		}
	}
	return false
}

// RootPath returns the repository root path of the parser.
func (p *Parser) RootPath() string {
	return p.rootPath
}
