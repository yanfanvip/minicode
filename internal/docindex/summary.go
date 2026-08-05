package docindex

import (
	"encoding/json"
	"fmt"
	"sort"
)

type pageRow struct {
	pageNum      int
	sectionTitle string
	headingLevel int
	labels       []string
	summary      string
	hasEmbedding bool
	indexedAt    int64
}

func pageDetailFromRow(r pageRow) *PageDetail {
	labels := r.labels
	if labels == nil {
		labels = []string{}
	}
	return &PageDetail{
		PageNum:      r.pageNum,
		SectionTitle: r.sectionTitle,
		HeadingLevel: r.headingLevel,
		Labels:       labels,
		Summary:      r.summary,
		HasEmbedding: r.hasEmbedding,
		IndexedAt:    r.indexedAt,
	}
}

func aggregateLabels(pages []pageRow) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, p := range pages {
		for _, label := range p.labels {
			if label == "" {
				continue
			}
			if _, ok := seen[label]; ok {
				continue
			}
			seen[label] = struct{}{}
			out = append(out, label)
		}
	}
	sort.Strings(out)
	return out
}

func buildDocSummary(docPath string, pages []pageRow) *DocSummary {
	if len(pages) == 0 {
		return nil
	}
	labels := aggregateLabels(pages)
	details := make([]*PageDetail, len(pages))
	hasEmbedding := true
	var indexedAt int64
	var summary string
	sectionCount := 0
	for i, p := range pages {
		details[i] = pageDetailFromRow(p)
		if p.sectionTitle != "" || p.pageNum > 1 {
			sectionCount++
		}
		if !p.hasEmbedding {
			hasEmbedding = false
		}
		if p.indexedAt > indexedAt {
			indexedAt = p.indexedAt
		}
		if summary == "" && p.summary != "" {
			summary = p.summary
		}
	}
	if sectionCount == 0 {
		sectionCount = len(pages)
	}
	return &DocSummary{
		DocPath:      docPath,
		PageCount:    len(pages),
		SectionCount: sectionCount,
		Pages:        details,
		Labels:       labels,
		LabelCount:   len(labels),
		HasEmbedding: hasEmbedding,
		Summary:      summary,
		IndexedAt:    indexedAt,
	}
}

// ListDocsEnriched returns document summaries with aggregated knowledge-point labels.
func (s *Store) ListDocsEnriched(dirPrefix string) ([]*DocSummary, error) {
	rows, err := s.db.Query(
		`SELECT doc_path, page_num, section_title, heading_level, labels, summary, indexed_at,
		        CASE WHEN embedding IS NOT NULL AND length(embedding) > 0 THEN 1 ELSE 0 END AS has_embedding
		 FROM doc_page_index
		 WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`'
		 ORDER BY doc_path ASC, page_num ASC`,
		likePrefix(dirPrefix),
	)
	if err != nil {
		return nil, fmt.Errorf("list docs enriched: %w", err)
	}
	defer rows.Close()

	byDoc := make(map[string][]pageRow)
	var order []string
	for rows.Next() {
		var docPath, sectionTitle, labelsJSON, summary string
		var pageNum, headingLevel, hasEmb int
		var indexedAt int64
		if err := rows.Scan(&docPath, &pageNum, &sectionTitle, &headingLevel, &labelsJSON, &summary, &indexedAt, &hasEmb); err != nil {
			return nil, fmt.Errorf("scan enriched doc: %w", err)
		}
		var labels []string
		_ = json.Unmarshal([]byte(labelsJSON), &labels)
		if _, ok := byDoc[docPath]; !ok {
			order = append(order, docPath)
		}
		byDoc[docPath] = append(byDoc[docPath], pageRow{
			pageNum:      pageNum,
			sectionTitle: sectionTitle,
			headingLevel: headingLevel,
			labels:       labels,
			summary:      summary,
			hasEmbedding: hasEmb == 1,
			indexedAt:    indexedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]*DocSummary, 0, len(order))
	for _, docPath := range order {
		if sum := buildDocSummary(docPath, byDoc[docPath]); sum != nil {
			out = append(out, sum)
		}
	}
	return out, nil
}

// GetDocDetail returns one document with all page knowledge points.
func (s *Store) GetDocDetail(docPath string) (*DocSummary, error) {
	rows, err := s.db.Query(
		`SELECT page_num, section_title, heading_level, labels, summary, indexed_at,
		        CASE WHEN embedding IS NOT NULL AND length(embedding) > 0 THEN 1 ELSE 0 END AS has_embedding
		 FROM doc_page_index
		 WHERE doc_path = ?
		 ORDER BY page_num ASC`,
		docPath,
	)
	if err != nil {
		return nil, fmt.Errorf("get doc detail: %w", err)
	}
	defer rows.Close()

	var pages []pageRow
	for rows.Next() {
		var sectionTitle, labelsJSON, summary string
		var pageNum, headingLevel, hasEmb int
		var indexedAt int64
		if err := rows.Scan(&pageNum, &sectionTitle, &headingLevel, &labelsJSON, &summary, &indexedAt, &hasEmb); err != nil {
			return nil, fmt.Errorf("scan doc detail: %w", err)
		}
		var labels []string
		_ = json.Unmarshal([]byte(labelsJSON), &labels)
		pages = append(pages, pageRow{
			pageNum:      pageNum,
			sectionTitle: sectionTitle,
			headingLevel: headingLevel,
			labels:       labels,
			summary:      summary,
			hasEmbedding: hasEmb == 1,
			indexedAt:    indexedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, nil
	}
	return buildDocSummary(docPath, pages), nil
}
