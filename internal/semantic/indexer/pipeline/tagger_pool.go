package pipeline

// TaggerPool caches tree-sitter taggers per language (placeholder for future reuse).
// Extract currently delegates to callgraph.ExtractFile which creates taggers per call;
// pooling can be added when gotreesitter exposes thread-safe reuse.
type TaggerPool struct{}

func NewTaggerPool() *TaggerPool { return &TaggerPool{} }
