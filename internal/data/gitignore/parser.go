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
	dir   string
	rules []ignoreRule
}

type ignoreRule struct {
	line        string
	lineNo      int
	negated     bool
	dirMatcher  *ignore.GitIgnore
	fileMatcher *ignore.GitIgnore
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

	for i, dir := range directories {
		if i > 0 && parser.IsIgnored(dir) {
			break
		}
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

func normalizeGitGlob(line string) string {
	return normalizeGitGlobSyntax(line, true)
}

func normalizeGitGlobForPath(line string) string {
	return normalizeGitGlobSyntax(line, false)
}

func normalizeGitGlobSyntax(line string, library bool) string {
	var normalized strings.Builder
	normalized.Grow(len(line))
	inClass := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if library && i+1 < len(line) && (line[i+1] == '?' || line[i+1] == '.') {
				i++
				normalized.WriteByte(line[i])
				continue
			}
			normalized.WriteByte(line[i])
			if i+1 < len(line) {
				i++
				normalized.WriteByte(line[i])
			}
		case '?':
			if library && !inClass {
				// go-gitignore quotes ?, while Git gives it single-character meaning.
				normalized.WriteString("[^/]")
			} else {
				normalized.WriteByte(line[i])
			}
		case '[':
			normalized.WriteByte(line[i])
			if !inClass && i+1 < len(line) && line[i+1] == '!' {
				i++
				normalized.WriteByte('^')
			}
			inClass = true
		case ']':
			inClass = false
			normalized.WriteByte(line[i])
		default:
			normalized.WriteByte(line[i])
		}
	}
	return normalized.String()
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
	rules := make([]ignoreRule, len(lines))
	for i, line := range lines {
		trimmed := strings.Trim(line, " ")
		negated := false
		if strings.HasPrefix(trimmed, "!") {
			lines[i] = strings.TrimPrefix(trimmed, "!")
			negated = true
		}
		pathLine := normalizeGitGlobForPath(lines[i])
		lines[i] = normalizeGitGlob(lines[i])
		rules[i] = ignoreRule{
			line:       pathLine,
			lineNo:     i + 1,
			negated:    negated,
			dirMatcher: ignore.CompileIgnoreLines(lines[i]),
		}
		// Directory-only patterns never match an ordinary file directly;
		// ignored directories are handled by the ancestor walk instead.
		if !strings.HasSuffix(strings.TrimSpace(lines[i]), "/") {
			rules[i].fileMatcher = ignore.CompileIgnoreLines(lines[i])
		}
	}

	p.layers = append(p.layers, ignoreLayer{dir: absPath, rules: rules})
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
	lineNumber := 0
	ignored := false
	// Evaluate every rule rather than only the library's final match: when a
	// Git-semantics guard rejects that last match, an earlier rule still counts.
	for _, rule := range l.rules {
		matcher, candidates := rule.fileMatcher, []string{relPath}
		if isDir {
			matcher, candidates = rule.dirMatcher, []string{relPath, relPath + "/"}
		}
		if matcher == nil {
			continue
		}
		for i, candidate := range candidates {
			_, pattern := matcher.MatchesPathHow(candidate)
			if pattern == nil {
				continue
			}
			line := strings.TrimSpace(rule.line)
			// X/* ignores X's immediate children, not X itself. The library
			// reaches X through the synthetic X/ spelling with an empty *.
			if isDir && i == 1 && strings.HasSuffix(line, "/*") {
				continue
			}
			// X/** ignores everything below X, not X itself, whatever its type.
			// X/**/ has the same owner boundary and directory-only contents.
			if prefix, ok := trailingContentsOwner(line); ok && contentsOwnerMatch(prefix, filepath.ToSlash(relPath)) {
				continue
			}
			// The library lets a pattern containing a slash match under any
			// prefix, and lets a single star cross deeper slashes. Git anchors
			// these patterns to the rule's directory and gives ** alone that
			// recursive meaning, for directory-only rules as well as files.
			globPattern := line
			if isDir {
				globPattern = strings.TrimSuffix(globPattern, "/")
			}
			if strings.Contains(globPattern, "/") && !ignoreGlobMatch(globPattern, filepath.ToSlash(relPath)) {
				continue
			}
			lineNumber = rule.lineNo
			ignored = !rule.negated
		}
	}
	return lineNumber > 0, ignored
}

func ignoreGlobMatch(pattern, relPath string) bool {
	patternParts := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	pathParts := strings.Split(relPath, "/")
	return ignoreGlobSegmentsMatch(patternParts, pathParts)
}

// ignoreGlobSegmentsMatch applies Git's segment semantics: an ordinary glob
// segment cannot cross a slash, while ** consumes zero or more whole segments.
func ignoreGlobSegmentsMatch(pattern, pathParts []string) bool {
	if len(pattern) == 0 {
		return len(pathParts) == 0
	}
	if pattern[0] == "**" {
		for i := 0; i <= len(pathParts); i++ {
			if ignoreGlobSegmentsMatch(pattern[1:], pathParts[i:]) {
				return true
			}
		}
		return false
	}
	if len(pathParts) == 0 {
		return false
	}
	matched, err := path.Match(pattern[0], pathParts[0])
	return err == nil && matched && ignoreGlobSegmentsMatch(pattern[1:], pathParts[1:])
}

func trailingContentsOwner(line string) (string, bool) {
	line = strings.TrimSuffix(line, "/")
	if !strings.HasSuffix(line, "/**") {
		return "", false
	}
	prefix := strings.TrimSuffix(line, "/**")
	for strings.HasSuffix(prefix, "/**") {
		prefix = strings.TrimSuffix(prefix, "/**")
	}
	if prefix == "**" {
		return "", false
	}
	return prefix, true
}

// contentsOwnerMatch reports whether relPath is an owner rather than contents
// of another path that also matches the owner prefix.
func contentsOwnerMatch(prefix, relPath string) bool {
	if !ignoreGlobMatch(prefix, relPath) {
		return false
	}
	for parent := path.Dir(relPath); parent != "." && parent != "/"; parent = path.Dir(parent) {
		if ignoreGlobMatch(prefix, parent) {
			return false
		}
	}
	return true
}

// RootPath returns the repository root path of the parser.
func (p *Parser) RootPath() string {
	return p.rootPath
}
