package apidoc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Forbidden 检查目录下（不含测试文件）的控制器代码：不能导入 imports 中的包，
// 不能出现 selectors 中的字段或方法调用（如 "DB"、"Apply"）。返回违规位置。
func Forbidden(dir string, imports, selectors []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var bad []string
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			for _, x := range imports {
				if p == x {
					bad = append(bad, fset.Position(im.Pos()).String()+" 导入 "+p)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				for _, x := range selectors {
					if sel.Sel.Name == x {
						bad = append(bad, fset.Position(sel.Pos()).String()+" 使用 ."+x)
					}
				}
			}
			return true
		})
	}
	return bad, nil
}
