package specs

import (
	"strings"

	"golang.org/x/net/html"
)

// table is one <table>'s rows, each a slice of cell text in document order.
// Header and data rows are not distinguished here -- a caller identifies the
// header by its content.
type table [][]string

// extractTables returns every <table> found under root, each flattened to its
// rows and cells. Tables are not expected to nest on these pages, so a
// matched <table> is not searched further for a nested one.
func extractTables(root *html.Node) []table {
	var tables []table
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "table" {
			tables = append(tables, extractRows(n))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return tables
}

// extractRows returns every <tr>'s cells under tableNode.
func extractRows(tableNode *html.Node) table {
	var rows table
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			rows = append(rows, extractCells(n))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(tableNode)
	return rows
}

// extractCells returns one row's <td>/<th> text, trimmed.
func extractCells(rowNode *html.Node) []string {
	var cells []string
	for c := rowNode.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
			cells = append(cells, strings.TrimSpace(cellText(c)))
		}
	}
	return cells
}

// cellText concatenates every text node under n, so inline markup (links,
// emphasis) contributes its text without a separator -- matching how the
// rendered page reads.
func cellText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// findListItems returns the text of every <li> under root, in document order.
func findListItems(root *html.Node) []string {
	var items []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "li" {
			items = append(items, strings.TrimSpace(cellText(n)))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return items
}

// findParagraphs returns the text of every <p> under root, in document order.
func findParagraphs(root *html.Node) []string {
	var paras []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "p" {
			paras = append(paras, strings.TrimSpace(cellText(n)))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return paras
}
