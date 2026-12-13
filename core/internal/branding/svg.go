package branding

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/rualens/rualens/core/internal/apimsg"
)

const (
	svgNS   = "http://www.w3.org/2000/svg"
	xlinkNS = "http://www.w3.org/1999/xlink"
)

// svgElements are the elements a logo may use: shapes, text, groups,
// gradients, clipping and masks. Scripts, styles, foreign content, images,
// links and animations are dropped with their content.
var svgElements = set("svg", "g", "defs", "title", "desc", "path", "rect", "circle", "ellipse", "line", "polyline",
	"polygon", "text", "tspan", "linearGradient", "radialGradient", "stop", "clipPath", "mask", "use", "symbol")

// svgAttributes are the attributes kept on those elements. Event handlers and
// anything else are dropped.
var svgAttributes = set("id", "class", "viewBox", "width", "height", "x", "y", "x1", "y1", "x2", "y2", "cx", "cy",
	"r", "rx", "ry", "fx", "fy", "d", "points", "transform", "fill", "fill-opacity", "fill-rule", "stroke",
	"stroke-width", "stroke-opacity", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray",
	"stroke-dashoffset", "opacity", "clip-path", "clip-rule", "mask", "offset", "stop-color", "stop-opacity",
	"gradientUnits", "gradientTransform", "spreadMethod", "clipPathUnits", "maskUnits", "maskContentUnits",
	"preserveAspectRatio", "font-family", "font-size", "font-weight", "font-style", "text-anchor",
	"dominant-baseline", "letter-spacing", "dx", "dy", "href", "version", "xml:space", "style")

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// SanitizeSVG rewrites an SVG document keeping only allowed elements and
// attributes. References may only point inside the document (#id), and
// url() values only to fragments, so the logo cannot load or run anything.
func SanitizeSVG(data []byte) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	var (
		out   bytes.Buffer
		depth int // open elements written
		skip  int // nesting inside a dropped element
		root  bool
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, apimsg.New("logo_invalid_svg", "the logo is not a valid SVG document")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 || !allowedElement(t.Name) || (!root && t.Name.Local != "svg") {
				if !root && skip == 0 && t.Name.Local != "svg" {
					return nil, apimsg.New("logo_not_svg", "the logo is not an SVG document")
				}
				skip++
				continue
			}
			out.WriteString("<" + t.Name.Local)
			if !root {
				out.WriteString(` xmlns="` + svgNS + `"`)
				root = true
			}
			for _, a := range t.Attr {
				name, ok := attrName(a.Name)
				if !ok || !safeValue(name, a.Value) {
					continue
				}
				out.WriteString(" " + name + `="`)
				xml.EscapeText(&out, []byte(a.Value))
				out.WriteString(`"`)
			}
			out.WriteString(">")
			depth++
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			out.WriteString("</" + t.Name.Local + ">")
			depth--
		case xml.CharData:
			if skip == 0 && depth > 0 {
				xml.EscapeText(&out, t)
			}
		case xml.Directive:
			// A DOCTYPE could declare entities.
			return nil, apimsg.New("logo_doctype", "the logo must not contain a DOCTYPE")
		}
		// Comments and processing instructions are dropped.
	}
	if !root || depth != 0 {
		return nil, apimsg.New("logo_not_svg", "the logo is not an SVG document")
	}
	return out.Bytes(), nil
}

func allowedElement(n xml.Name) bool {
	return (n.Space == svgNS || n.Space == "") && svgElements[n.Local]
}

// attrName returns the name to write an attribute under, and whether it is
// kept. Namespace declarations are dropped: the root gets the SVG one.
func attrName(n xml.Name) (string, bool) {
	switch {
	case n.Space == "" && strings.HasPrefix(strings.ToLower(n.Local), "on"):
		return "", false
	case n.Space == "" && n.Local != "xmlns":
		return n.Local, svgAttributes[n.Local]
	case n.Space == xlinkNS && n.Local == "href":
		return "href", true
	case n.Space == "http://www.w3.org/XML/1998/namespace" && n.Local == "space":
		return "xml:space", true
	}
	return "", false
}

// safeValue refuses references outside the document.
func safeValue(name, v string) bool {
	lower := strings.ToLower(strings.Join(strings.Fields(v), ""))
	if name == "href" {
		return strings.HasPrefix(lower, "#")
	}
	for rest := lower; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			break
		}
		rest = strings.TrimLeft(rest[i+len("url("):], `'"`)
		if !strings.HasPrefix(rest, "#") {
			return false
		}
	}
	return !strings.Contains(lower, "expression(") && !strings.Contains(lower, "javascript:") && !strings.Contains(lower, "@import")
}
