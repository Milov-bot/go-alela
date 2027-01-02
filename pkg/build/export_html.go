package build

import (
	"fmt"
	"html"
	"strings"
)

func htmlSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
func tagNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == ':' || c == '_'
}

// rebaseStaticHTML rewrites only URL-bearing attributes on start tags,
// preserving comments, inline script/style content and external URLs. This is
// not an HTML sanitizer; input is the framework's trusted rendered HTML.
func rebaseStaticHTML(source, base string) (string, error) {
	var out strings.Builder
	lowerBytes := []byte(source)
	for i, c := range lowerBytes {
		if c >= 'A' && c <= 'Z' {
			lowerBytes[i] = c + 32
		}
	}
	lower := string(lowerBytes)
	for i := 0; i < len(source); {
		n := strings.IndexByte(source[i:], '<')
		if n < 0 {
			out.WriteString(source[i:])
			break
		}
		n += i
		out.WriteString(source[i:n])
		i = n
		if strings.HasPrefix(source[i:], "<!--") {
			end := strings.Index(source[i+4:], "-->")
			if end < 0 {
				return "", fmt.Errorf("unterminated HTML comment")
			}
			end += i + 7
			out.WriteString(source[i:end])
			i = end
			continue
		}
		if i+1 >= len(source) || !tagNameByte(source[i+1]) {
			out.WriteByte(source[i])
			i++
			continue
		}
		nameStart := i + 1
		j := nameStart
		for j < len(source) && tagNameByte(source[j]) {
			j++
		}
		name := strings.ToLower(source[nameStart:j])
		out.WriteString(source[i:j])
		i = j
		for i < len(source) {
			if source[i] == '>' {
				out.WriteByte('>')
				i++
				break
			}
			if htmlSpace(source[i]) || source[i] == '/' {
				out.WriteByte(source[i])
				i++
				continue
			}
			start := i
			for i < len(source) && !htmlSpace(source[i]) && source[i] != '=' && source[i] != '>' && source[i] != '/' {
				i++
			}
			if i == start {
				out.WriteByte(source[i])
				i++
				continue
			}
			attr := strings.ToLower(source[start:i])
			out.WriteString(source[start:i])
			for i < len(source) && htmlSpace(source[i]) {
				out.WriteByte(source[i])
				i++
			}
			if i == len(source) || source[i] != '=' {
				continue
			}
			out.WriteByte('=')
			i++
			for i < len(source) && htmlSpace(source[i]) {
				out.WriteByte(source[i])
				i++
			}
			if i == len(source) {
				break
			}
			var quote byte
			if source[i] == '"' || source[i] == '\'' {
				quote = source[i]
				out.WriteByte(quote)
				i++
			}
			start = i
			if quote != 0 {
				for i < len(source) && source[i] != quote {
					i++
				}
			} else {
				for i < len(source) && !htmlSpace(source[i]) && source[i] != '>' {
					i++
				}
			}
			value := source[start:i]
			decoded := html.UnescapeString(value)
			if attr == "srcset" && base != "/" {
				for _, candidate := range strings.Split(decoded, ",") {
					candidate = strings.TrimSpace(candidate)
					if strings.HasPrefix(candidate, "/") && !strings.HasPrefix(candidate, "//") {
						return "", fmt.Errorf("root-relative srcset is unsupported under a base path; use relative or absolute URLs")
					}
				}
			}
			switch attr {
			case "src", "href", "poster", "action", "formaction", "cite", "data", "xlink:href":
				if decoded == "/_alela/live.js" || strings.HasPrefix(decoded, "/_alela/live.js?") {
					return "", fmt.Errorf("static export does not support Alela live runtime")
				}
				if base != "/" && strings.HasPrefix(decoded, "/") && !strings.HasPrefix(decoded, "//") {
					// Preserve existing escaping wherever possible; escape a decoded
					// entity-leading slash to avoid introducing invalid markup.
					if strings.HasPrefix(value, "/") {
						value = base + value[1:]
					} else {
						value = html.EscapeString(base + decoded[1:])
					}
				}
			}
			out.WriteString(value)
			if quote != 0 {
				if i == len(source) {
					return "", fmt.Errorf("unterminated HTML attribute")
				}
				out.WriteByte(quote)
				i++
			}
		}
		// Script/style contents and raw-text areas can contain literal HTML.
		if name == "script" || name == "style" || name == "textarea" || name == "title" {
			search := i
			closing := "</" + name
			for {
				n := strings.Index(lower[search:], closing)
				if n < 0 {
					return "", fmt.Errorf("unterminated %s", name)
				}
				n += search
				k := n + len(closing)
				if k == len(source) || htmlSpace(source[k]) || source[k] == '>' || source[k] == '/' {
					out.WriteString(source[i:n])
					i = n
					break
				}
				search = k
			}
		}
	}
	return out.String(), nil
}
