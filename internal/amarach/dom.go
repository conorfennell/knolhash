package amarach

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// Small helpers over golang.org/x/net/html for the per-venue HTML parsers.
// Selectors are deliberately simple: a tag name, a class, or both.

type node = html.Node

func parseHTML(b []byte) (*node, error) { return html.Parse(bytes.NewReader(b)) }

func attr(n *node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *node, class string) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

// match reports whether n matches "tag", ".class" or "tag.class".
func match(n *node, sel string) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if strings.Contains(sel, ",") { // "p,h2,h3": any of them
		for _, one := range strings.Split(sel, ",") {
			if match(n, strings.TrimSpace(one)) {
				return true
			}
		}
		return false
	}
	tag, class, _ := strings.Cut(sel, ".")
	if tag != "" && n.Data != tag {
		return false
	}
	return class == "" || hasClass(n, class)
}

// all returns every descendant of n matching sel, in document order.
func all(n *node, sel string) []*node {
	var out []*node
	var walk func(*node)
	walk = func(c *node) {
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if match(k, sel) {
				out = append(out, k)
			}
			walk(k)
		}
	}
	walk(n)
	return out
}

// first returns the first descendant matching sel, or nil.
func first(n *node, sel string) *node {
	if n == nil {
		return nil
	}
	if r := all(n, sel); len(r) > 0 {
		return r[0]
	}
	return nil
}

// text is the whitespace-collapsed text content of n ("" for nil).
func text(n *node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*node)
	walk = func(c *node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
			b.WriteByte(' ')
		}
		if c.Type == html.ElementNode && (c.Data == "script" || c.Data == "style") {
			return
		}
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// firstText is text(first(n, sel)).
func firstText(n *node, sel string) string { return text(first(n, sel)) }

// href returns the first link inside n (or n itself) whose URL contains want
// ("" matches any link).
func href(n *node, want string) string {
	if n == nil {
		return ""
	}
	if n.Type == html.ElementNode && n.Data == "a" && strings.Contains(attr(n, "href"), want) {
		return attr(n, "href")
	}
	for _, a := range all(n, "a") {
		if h := attr(a, "href"); h != "" && strings.Contains(h, want) && !strings.HasPrefix(h, "#") {
			return h
		}
	}
	return ""
}

// ancestor returns the nearest ancestor of n matching sel, or nil.
func ancestor(n *node, sel string) *node {
	for p := n.Parent; p != nil; p = p.Parent {
		if match(p, sel) {
			return p
		}
	}
	return nil
}
