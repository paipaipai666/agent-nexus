package guard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var machineDirectives = regexp.MustCompile(`^//(go:|line |export |\+build|nolint|lint:|revive:|goland:|aspell:| Code generated .* DO NOT EDIT\.)`)

func collectAllowedComments(file *ast.File) map[*ast.CommentGroup]bool {
	allowed := map[*ast.CommentGroup]bool{}
	add := func(group *ast.CommentGroup) {
		if group != nil {
			allowed[group] = true
		}
	}
	add(file.Doc)
	ast.Inspect(file, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.FuncDecl:
			add(value.Doc)
		case *ast.GenDecl:
			add(value.Doc)
			for _, spec := range value.Specs {
				switch entry := spec.(type) {
				case *ast.TypeSpec:
					add(entry.Doc)
				case *ast.ValueSpec:
					add(entry.Doc)
				}
			}
		case *ast.Field:
			add(value.Doc)
		}
		return true
	})
	return allowed
}

func isMachineDirective(group *ast.CommentGroup) bool {
	if len(group.List) == 0 {
		return false
	}
	for _, comment := range group.List {
		if !machineDirectives.MatchString(comment.Text) {
			return false
		}
	}
	return true
}

func TestGoSourceHasNoProseComments(t *testing.T) {
	goDir := filepath.Join(repoRoot(t), "go")
	violations := []string{}
	walkErr := filepath.WalkDir(goDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "testdata" || strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		fileSet := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(fileSet, current, nil, parser.ParseComments)
		if parseErr != nil {
			return parseErr
		}
		relative, err := filepath.Rel(goDir, current)
		if err != nil {
			return err
		}
		allowed := collectAllowedComments(parsed)
		for _, group := range parsed.Comments {
			if allowed[group] || isMachineDirective(group) {
				continue
			}
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "/*") {
					violations = append(violations, filepath.ToSlash(relative)+":"+strconv.Itoa(fileSet.Position(comment.Pos()).Line)+" block comment: "+comment.Text)
					continue
				}
				violations = append(violations, filepath.ToSlash(relative)+":"+strconv.Itoa(fileSet.Position(comment.Pos()).Line)+" "+comment.Text)
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk go module: %v", walkErr)
	}
	if len(violations) == 0 {
		return
	}
	for _, violation := range violations {
		t.Errorf("prose comment: %s", violation)
	}
	t.Errorf("%d prose comments; keep documentation as doc comments on the declaration or delete the comment", len(violations))
}
