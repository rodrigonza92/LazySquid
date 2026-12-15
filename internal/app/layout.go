package app

// gridLayout returns the column width and row height of the 2x2 panel grid
// for a terminal of the given size. It is the single source of truth for
// the grid math, shared by the render path (view.go) and the update path
// (syncLogViewportSize) so the persisted log viewport is sized exactly like
// the renderer sizes it.
//
// The render path spends its vertical budget on three non-panel rows: one
// top padding row (REQ-VIS-1), one inter-row gap row between the two panel
// rows (REQ-VIS-2), and one footer row. contentH = totalH - 2 removes the
// top padding and the footer; the - 1 in rowH = (contentH - 1) / 2 removes
// the inter-row gap. The (totalW - 1) / 2 width removes the 1-char gap
// between the two columns.
func gridLayout(totalW, totalH int) (colW, rowH int) {
	contentH := totalH - 2
	colW = (totalW - 1) / 2
	rowH = (contentH - 1) / 2
	return colW, rowH
}
