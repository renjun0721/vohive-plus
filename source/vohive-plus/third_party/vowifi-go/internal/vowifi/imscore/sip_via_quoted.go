package imscore

import "strings"

// sipgo v1.4.0 corrupts the parameter name after a quoted Via value.
// A quoted SIP token and its unquoted spelling are semantically equivalent.
// Normalize only that subset before calling the existing Via parser, leaving
// opaque quoted strings and all other headers unchanged.
func normalizeViaQuotedTokens(value string) string {
	var out strings.Builder
	for i := 0; i < len(value); {
		if value[i] != '"' {
			out.WriteByte(value[i])
			i++
			continue
		}
		end := i + 1
		for end < len(value) {
			if value[end] == '\\' {
				end += 2
				continue
			}
			if value[end] == '"' {
				break
			}
			end++
		}
		if end >= len(value) {
			out.WriteString(value[i:])
			break
		}
		token := value[i+1 : end]
		valid := i > 0 && value[i-1] == '=' && token != ""
		for j := 0; j < len(token) && valid; j++ {
			c := token[j]
			valid = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-.!%*_+`'~", rune(c))
		}
		if valid {
			out.WriteString(token)
		} else {
			out.WriteString(value[i : end+1])
		}
		i = end + 1
	}
	return out.String()
}
