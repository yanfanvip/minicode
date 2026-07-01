package files

// NonExpandableDirNames are large or irrelevant dirs — listed but not recursed into.
var NonExpandableDirNames = map[string]struct{}{
	".git":         {},
	".minicode":    {},
	"node_modules": {},
	"vendor":       {},
	"dist":         {},
	"build":        {},
	"__pycache__":  {},
	"out":          {},
	"target":       {},
	".venv":        {},
	"venv":         {},
	"env":          {},
	"coverage":     {},
	".next":        {},
	".nuxt":        {},
	".cache":       {},
}

// IsNonExpandableDir reports whether a directory name should not be expanded in trees.
func IsNonExpandableDir(name string) bool {
	_, ok := NonExpandableDirNames[name]
	return ok
}
