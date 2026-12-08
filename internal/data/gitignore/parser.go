package gitignore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	ignore "github.com/sabhiram/go-gitignore"
)

type ignoreLayer struct {
	dir     string
	ignorer *ignore.GitIgnore
	negated map[int]bool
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
	negated := make(map[int]bool)
	for i, line := range lines {
		trimmed := strings.Trim(line, " ")
		if strings.HasPrefix(trimmed, "!") {
			lines[i] = strings.TrimPrefix(trimmed, "!")
			negated[i+1] = true
		}
	}

	p.layers = append(p.layers, ignoreLayer{
		dir:     absPath,
		ignorer: ignore.CompileIgnoreLines(lines...),
		negated: negated,
	})
	p.loadedDirs[absPath] = true
	return nil
}

// IsIgnored checks if the given path should be ignored.
func (p *Parser) IsIgnored(path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}

	ignored := false
	for _, layer := range p.layers {
		relPath, err := filepath.Rel(layer.dir, absPath)
		if err != nil || relPath == "." || relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
			continue
		}
		if matched, layerIgnored := layer.matches(relPath); matched {
			ignored = layerIgnored
		}
	}
	return ignored
}

func (l ignoreLayer) matches(relPath string) (bool, bool) {
	lineNumber := 0
	ignored := false
	for _, candidate := range []string{relPath, relPath + "/"} {
		_, pattern := l.ignorer.MatchesPathHow(candidate)
		if pattern != nil && pattern.LineNo >= lineNumber {
			lineNumber = pattern.LineNo
			ignored = !l.negated[lineNumber]
		}
	}
	return lineNumber > 0, ignored
}

// RootPath returns the repository root path of the parser.
func (p *Parser) RootPath() string {
	return p.rootPath
}
