package asciidoc

import (
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var windowsRootRx = regexp.MustCompile(`^(?:[a-zA-Z]:)?[\\/]`)

// isRootPath は絶対パスかどうかを返します。
func isRootPath(p string) bool {
	return strings.HasPrefix(p, "/") || runtime.GOOS == "windows" && windowsRootRx.MatchString(p)
}

// partitionPath はパスを、ルートと "." を除いた区間に分けます。
func partitionPath(p string) (root string, segments []string) {
	p = filepath.ToSlash(p)
	switch {
	case strings.HasPrefix(p, "//"):
		root = "//"
	case strings.HasPrefix(p, "/"):
		root = "/"
	case isRootPath(p):
		root = p[:strings.Index(p, "/")+1]
	case strings.HasPrefix(p, "./"):
		root = "./"
	}
	p = strings.TrimRight(p[len(root):], "/")
	if p == "" {
		return root, nil
	}
	return root, slices.DeleteFunc(strings.Split(p, "/"), func(s string) bool { return s == "." })
}

func joinPath(root string, segments ...[]string) string {
	return root + strings.Join(slices.Concat(segments...), "/")
}

// descendsFrom は p が base 自身か、その下にあるパスかどうかを返します。
func descendsFrom(p, base string) bool {
	return p == base || strings.HasPrefix(p, strings.TrimSuffix(base, "/")+"/")
}

// climb は区間のうち ".." を解決します。floor より上には戻らず、戻ろうとしたら blocked を呼びます。
func climb(segments []string, floor int, blocked func()) []string {
	var resolved []string
	for _, segment := range segments {
		switch {
		case segment != "..":
			resolved = append(resolved, segment)
		case len(resolved) > floor:
			resolved = resolved[:len(resolved)-1]
		default:
			blocked()
		}
	}
	return resolved
}

// SystemPath は文書から参照されるファイルのパスを、start (なければ基準ディレクトリ) を起点に解決します。
// safe モード以上では基準ディレクトリの外を指すパスを中に収め、警告します。name は警告に使う対象の名前です。
func (d *Document) SystemPath(target, start, name string) string {
	base := filepath.ToSlash(d.BaseDir)
	jailed := d.Safe >= SafeSafe
	switch {
	case start == "":
		start = base
	case !isRootPath(start):
		start = strings.TrimSuffix(base, "/") + "/" + start
	}
	start = filepath.ToSlash(start)
	jailRoot, jail := partitionPath(base)
	outside := func() { d.Warn(name + " is outside of jail; recovering automatically") }

	root, segments := partitionPath(target)
	if isRootPath(target) {
		segments = climb(segments, 0, func() {})
		if p := joinPath(root, segments); !jailed || descendsFrom(p, base) {
			return p
		}
		outside()
		return joinPath(jailRoot, jail, segments)
	}
	startRoot, startSegments := partitionPath(start)
	recheck := jailed && !descendsFrom(start, base)
	if recheck && startRoot != jailRoot {
		d.Warn("start path for " + name + " is outside of jail root; recovering automatically")
		startRoot, startSegments, recheck = jailRoot, jail, false
	}
	resolved := slices.Concat(startSegments, segments)
	if slices.Contains(resolved, "..") {
		floor, warned := 0, !jailed
		if jailed {
			floor = len(jail)
		}
		resolved = climb(resolved, floor, func() {
			if !warned {
				d.Warn(name + " has illegal reference to ancestor of jail; recovering automatically")
				warned = true
			}
		})
	}
	p := joinPath(startRoot, resolved)
	if recheck && !descendsFrom(p, base) {
		outside()
		return joinPath(jailRoot, jail, segments)
	}
	return p
}

// relativePath は基準ディレクトリから見た相対パスを返します。
func (d *Document) relativePath(p string) string {
	if rel, err := filepath.Rel(d.BaseDir, p); err == nil {
		return filepath.ToSlash(rel)
	}
	return p
}
