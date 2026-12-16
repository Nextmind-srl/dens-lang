package codegen

// builtinForm: form bodies (application/x-www-form-urlencoded and text fields of multipart/form-data) -> ctx.Form / ctx.FormAll.
const builtinForm = `
// _parseForm reads a buffered request body as a form: Form has the first value of each field, FormAll every value.
// File parts of multipart/form-data are skipped (only text fields are returned); a text field is limited to 1 MiB.
func _parseForm(ct string, raw []byte) (map[string]string, map[string][]string) {
	one, all := map[string]string{}, map[string][]string{}
	if len(raw) == 0 {
		return one, all
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return one, all
	}
	switch mt {
	case "application/x-www-form-urlencoded":
		if vals, _ := url.ParseQuery(string(raw)); vals != nil {
			all = vals
		}
	case "multipart/form-data":
		mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
		for {
			p, perr := mr.NextPart()
			if perr != nil {
				break
			}
			if p.FileName() != "" || p.FormName() == "" {
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(p, 1<<20))
			all[p.FormName()] = append(all[p.FormName()], string(b))
		}
	}
	for k, v := range all {
		if len(v) > 0 {
			one[k] = v[0]
		}
	}
	return one, all
}
`

// builtinXML: X.* helpers, the XML twin of J.* (paths are element names separated by dots, relative to the root
// element; "@name" at the end of a path reads an attribute; namespaces are ignored).
const builtinXML = `
type _densXML struct{}

var X _densXML

type _xmlNode struct {
	name string
	attr map[string]string
	text string
	kids []*_xmlNode
}

var _densXCache struct {
	sync.Mutex
	raw  [4]string
	doc  [4]*_xmlNode
	next int
}

func (_densXML) parse(raw string) *_xmlNode {
	c := &_densXCache
	c.Lock()
	defer c.Unlock()
	for i := range c.raw {
		if c.raw[i] == raw && raw != "" {
			return c.doc[i]
		}
	}
	var root *_xmlNode
	var stack []*_xmlNode
	d := xml.NewDecoder(strings.NewReader(raw))
	ok := true
	for ok {
		tok, err := d.Token()
		if err != nil {
			ok = err == io.EOF && root != nil && len(stack) == 0
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &_xmlNode{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				n.attr[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				if root != nil {
					ok = false
					break
				}
				root = n
			} else {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			n := stack[len(stack)-1]
			n.text = strings.TrimSpace(n.text)
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if !ok {
		root = nil
	}
	c.raw[c.next], c.doc[c.next] = raw, root
	c.next = (c.next + 1) % len(c.raw)
	return root
}

// find returns the values (element text, or attribute value after "@") of every node matching path.
func (x _densXML) find(raw, path string) ([]string, bool) {
	root := x.parse(raw)
	if root == nil {
		return nil, false
	}
	attr := ""
	if i := strings.LastIndex(path, "@"); i >= 0 {
		path, attr = path[:i], path[i+1:]
	}
	nodes := []*_xmlNode{root}
	if path != "" {
		for _, seg := range strings.Split(strings.TrimSuffix(path, "."), ".") {
			var next []*_xmlNode
			for _, n := range nodes {
				for _, k := range n.kids {
					if k.name == seg {
						next = append(next, k)
					}
				}
			}
			nodes = next
		}
	}
	var out []string
	for _, n := range nodes {
		if attr != "" {
			if v, has := n.attr[attr]; has {
				out = append(out, v)
			}
		} else {
			out = append(out, n.text)
		}
	}
	return out, len(out) > 0
}

// str returns the first match (or the default, or ""): X.str(ctx.Body, "Object.Key").
func (x _densXML) str(raw, path string, def ...string) string {
	if v, ok := x.find(raw, path); ok {
		return v[0]
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// strs returns every match: X.strs(ctx.Body, "Object.Key") -> []string.
func (x _densXML) strs(raw, path string) []string {
	v, _ := x.find(raw, path)
	return v
}

func (x _densXML) has(raw, path string) bool {
	_, ok := x.find(raw, path)
	return ok
}

func (x _densXML) count(raw, path string) int {
	v, _ := x.find(raw, path)
	return len(v)
}

func (x _densXML) int(raw, path string, def ...int) int {
	if v, ok := x.find(raw, path); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v[0])); err == nil {
			return n
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

func (x _densXML) float(raw, path string, def ...float64) float64 {
	if v, ok := x.find(raw, path); ok {
		if n, err := strconv.ParseFloat(strings.TrimSpace(v[0]), 64); err == nil {
			return n
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

func (x _densXML) bool(raw, path string, def ...bool) bool {
	if v, ok := x.find(raw, path); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v[0])); err == nil {
			return b
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return false
}

// valid reports whether raw is one well-formed XML document.
func (x _densXML) valid(raw string) bool { return x.parse(raw) != nil }

// esc escapes text for use inside an element or an attribute value: "<Key>" + X.esc(k) + "</Key>".
func (_densXML) esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
`
