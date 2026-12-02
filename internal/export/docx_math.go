package export

import (
	"regexp"
	"strings"
	"unicode"
)

var ommlSymbols = map[string]string{
	"alpha":          "α",
	"beta":           "β",
	"gamma":          "γ",
	"delta":          "δ",
	"epsilon":        "ε",
	"varepsilon":     "ε",
	"zeta":           "ζ",
	"eta":            "η",
	"theta":          "θ",
	"vartheta":       "ϑ",
	"iota":           "ι",
	"kappa":          "κ",
	"lambda":         "λ",
	"mu":             "μ",
	"nu":             "ν",
	"xi":             "ξ",
	"pi":             "π",
	"rho":            "ρ",
	"sigma":          "σ",
	"tau":            "τ",
	"upsilon":        "υ",
	"phi":            "φ",
	"varphi":         "ϕ",
	"chi":            "χ",
	"psi":            "ψ",
	"omega":          "ω",
	"Gamma":          "Γ",
	"Delta":          "Δ",
	"Theta":          "Θ",
	"Lambda":         "Λ",
	"Xi":             "Ξ",
	"Pi":             "Π",
	"Sigma":          "Σ",
	"Phi":            "Φ",
	"Psi":            "Ψ",
	"Omega":          "Ω",
	"pm":             "±",
	"mp":             "∓",
	"times":          "×",
	"div":            "÷",
	"cdot":           "·",
	"ast":            "∗",
	"le":             "≤",
	"leq":            "≤",
	"ge":             "≥",
	"geq":            "≥",
	"ne":             "≠",
	"neq":            "≠",
	"approx":         "≈",
	"equiv":          "≡",
	"sim":            "∼",
	"propto":         "∝",
	"infty":          "∞",
	"partial":        "∂",
	"nabla":          "∇",
	"sum":            "∑",
	"prod":           "∏",
	"int":            "∫",
	"iint":           "∬",
	"iiint":          "∭",
	"oint":           "∮",
	"in":             "∈",
	"notin":          "∉",
	"subset":         "⊂",
	"subseteq":       "⊆",
	"supset":         "⊃",
	"supseteq":       "⊇",
	"cup":            "∪",
	"cap":            "∩",
	"emptyset":       "∅",
	"forall":         "∀",
	"exists":         "∃",
	"neg":            "¬",
	"land":           "∧",
	"lor":            "∨",
	"to":             "→",
	"rightarrow":     "→",
	"leftarrow":      "←",
	"leftrightarrow": "↔",
	"Rightarrow":     "⇒",
	"Leftarrow":      "⇐",
	"Leftrightarrow": "⇔",
	"mapsto":         "↦",
	"degree":         "°",
	"circ":           "°",
	"dots":           "…",
	"ldots":          "…",
	"cdots":          "⋯",
	"quad":           " ",
	"qquad":          "  ",
	"sin":            "sin",
	"cos":            "cos",
	"tan":            "tan",
	"log":            "log",
	"ln":             "ln",
	"exp":            "exp",
	"lim":            "lim",
	"max":            "max",
	"min":            "min",
}

var mathDelimWrapRe = regexp.MustCompile(`^\$\$[\s\S]*\$\$$`)

// latexToOMML converts a LaTeX math string into Word-compatible Office Math Markup Language (<m:oMath>...</m:oMath>).
func latexToOMML(rawTex string) string {
	cleaned := strings.TrimSpace(SanitizeXMLText(rawTex))
	if mathDelimWrapRe.MatchString(cleaned) && len(cleaned) >= 4 {
		cleaned = strings.TrimSpace(cleaned[2 : len(cleaned)-2])
	} else if strings.HasPrefix(cleaned, "$$") && strings.HasSuffix(cleaned, "$$") && len(cleaned) >= 4 {
		cleaned = strings.TrimSpace(cleaned[2 : len(cleaned)-2])
	} else if strings.HasPrefix(cleaned, "$") && strings.HasSuffix(cleaned, "$") && len(cleaned) >= 2 {
		cleaned = strings.TrimSpace(cleaned[1 : len(cleaned)-1])
	} else if strings.HasPrefix(cleaned, `\[`) && strings.HasSuffix(cleaned, `\]`) && len(cleaned) >= 4 {
		cleaned = strings.TrimSpace(cleaned[2 : len(cleaned)-2])
	} else if strings.HasPrefix(cleaned, `\(`) && strings.HasSuffix(cleaned, `\)`) && len(cleaned) >= 4 {
		cleaned = strings.TrimSpace(cleaned[2 : len(cleaned)-2])
	}
	if cleaned == "" {
		return ""
	}
	p := &ommlParser{src: cleaned}
	inner := p.parseExpr(0)
	if inner == "" {
		inner = ommlRun(cleaned)
	}
	return `<m:oMath>` + inner + `</m:oMath>`
}

type ommlParser struct {
	src string
	pos int
}

func ommlRun(txt string) string {
	if txt == "" {
		return ""
	}
	return `<m:r><m:t xml:space="preserve">` + xmlEscape(txt) + `</m:t></m:r>`
}

func (p *ommlParser) skipSpaces() {
	for p.pos < len(p.src) {
		r := rune(p.src[p.pos])
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			p.pos++
			continue
		}
		break
	}
}

func (p *ommlParser) readBracedRaw() (string, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) || p.src[p.pos] != '{' {
		return "", false
	}
	p.pos++
	start := p.pos
	depth := 1
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == '\\' && p.pos+1 < len(p.src) {
			p.pos += 2
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				content := p.src[start:p.pos]
				p.pos++
				return content, true
			}
		}
		p.pos++
	}
	return p.src[start:], true
}

func (p *ommlParser) readBracketRaw() (string, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) || p.src[p.pos] != '[' {
		return "", false
	}
	p.pos++
	start := p.pos
	depth := 1
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == '\\' && p.pos+1 < len(p.src) {
			p.pos += 2
			continue
		}
		if ch == '[' {
			depth++
		} else if ch == ']' {
			depth--
			if depth == 0 {
				content := p.src[start:p.pos]
				p.pos++
				return content, true
			}
		}
		p.pos++
	}
	p.pos = start - 1
	return "", false
}

func (p *ommlParser) readCommand() string {
	// caller sits right after '\'
	start := p.pos
	for p.pos < len(p.src) && unicode.IsLetter(rune(p.src[p.pos])) {
		p.pos++
	}
	if p.pos > start {
		return p.src[start:p.pos]
	}
	if p.pos < len(p.src) {
		ch := string(p.src[p.pos])
		p.pos++
		return ch
	}
	return ""
}

func (p *ommlParser) parseSubSource(raw string, depth int) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	sub := &ommlParser{src: raw}
	return sub.parseExpr(depth + 1)
}

func (p *ommlParser) parseScriptArg(depth int) string {
	if depth > 32 {
		return ""
	}
	if raw, ok := p.readBracedRaw(); ok {
		return p.parseSubSource(raw, depth)
	}
	return p.parseBaseAtom(depth + 1)
}

func (p *ommlParser) parseBaseAtom(depth int) string {
	if depth > 32 {
		return ""
	}
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return ""
	}

	if raw, ok := p.readBracedRaw(); ok {
		return p.parseSubSource(raw, depth)
	}

	ch := p.src[p.pos]
	if ch == '\\' {
		p.pos++
		cmd := p.readCommand()
		switch cmd {
		case "frac", "dfrac", "tfrac":
			numRaw, hasNum := p.readBracedRaw()
			var numXML, denXML string
			if hasNum {
				numXML = p.parseSubSource(numRaw, depth)
			} else {
				numXML = p.parseBaseAtom(depth + 1)
			}
			denRaw, hasDen := p.readBracedRaw()
			if hasDen {
				denXML = p.parseSubSource(denRaw, depth)
			} else {
				denXML = p.parseBaseAtom(depth + 1)
			}
			return `<m:f><m:num>` + numXML + `</m:num><m:den>` + denXML + `</m:den></m:f>`

		case "sqrt":
			degRaw, hasDeg := p.readBracketRaw()
			var bodyXML string
			if raw, ok := p.readBracedRaw(); ok {
				bodyXML = p.parseSubSource(raw, depth)
			} else {
				bodyXML = p.parseBaseAtom(depth + 1)
			}
			if hasDeg && strings.TrimSpace(degRaw) != "" {
				degXML := p.parseSubSource(degRaw, depth)
				return `<m:rad><m:deg>` + degXML + `</m:deg><m:e>` + bodyXML + `</m:e></m:rad>`
			}
			return `<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>` + bodyXML + `</m:e></m:rad>`

		case "text", "mathrm", "mathbf", "mathit", "mathsf", "operatorname":
			if raw, ok := p.readBracedRaw(); ok {
				return ommlRun(raw)
			}
			return ""

		case "hat", "widehat", "bar", "tilde", "widetilde", "vec", "dot", "ddot", "check", "breve", "acute", "grave":
			chrMap := map[string]string{
				"hat":       "&#x0302;",
				"widehat":   "&#x0302;",
				"bar":       "&#x0304;",
				"tilde":     "&#x0303;",
				"widetilde": "&#x0303;",
				"vec":       "&#x20D7;",
				"dot":       "&#x0307;",
				"ddot":      "&#x0308;",
				"check":     "&#x030C;",
				"breve":     "&#x0306;",
				"acute":     "&#x0301;",
				"grave":     "&#x0300;",
			}
			var innerXML string
			if raw, ok := p.readBracedRaw(); ok {
				innerXML = p.parseSubSource(raw, depth)
			} else {
				innerXML = p.parseBaseAtom(depth + 1)
			}
			return `<m:acc><m:accPr><m:chr m:val="` + chrMap[cmd] + `"/></m:accPr><m:e>` + innerXML + `</m:e></m:acc>`

		case "overline", "underline":
			pos := "top"
			if cmd == "underline" {
				pos = "bot"
			}
			var innerXML string
			if raw, ok := p.readBracedRaw(); ok {
				innerXML = p.parseSubSource(raw, depth)
			} else {
				innerXML = p.parseBaseAtom(depth + 1)
			}
			return `<m:bar><m:barPr><m:pos m:val="` + pos + `"/></m:barPr><m:e>` + innerXML + `</m:e></m:bar>`

		case "left":
			p.skipSpaces()
			beg := "("
			if p.pos < len(p.src) {
				if p.src[p.pos] == '.' {
					beg = ""
					p.pos++
				} else if strings.HasPrefix(p.src[p.pos:], `\{`) {
					beg = "{"
					p.pos += 2
				} else {
					beg = string(p.src[p.pos])
					p.pos++
				}
			}
			inner, end := p.parseUntilRight(depth + 1)
			return `<m:d><m:dPr><m:begChr m:val="` + xmlEscape(beg) + `"/><m:endChr m:val="` + xmlEscape(end) + `"/></m:dPr><m:e>` + inner + `</m:e></m:d>`

		case "right":
			return ""

		case "{", "}", "$", "%", "&", "_", "#":
			return ommlRun(cmd)
		case ",", ";", ":", " ":
			return ommlRun(" ")
		case "!":
			return ""
		case `\`:
			return ommlRun("; ")
		default:
			if sym, ok := ommlSymbols[cmd]; ok {
				return ommlRun(sym)
			}
			if raw, ok := p.readBracedRaw(); ok {
				return ommlRun(`\`+cmd+"(") + p.parseSubSource(raw, depth) + ommlRun(")")
			}
			return ommlRun(`\` + cmd)
		}
	}

	// Consume one rune cleanly for UTF-8 safety.
	r := rune(p.src[p.pos])
	size := 1
	if r >= 0x80 {
		for _, dec := range p.src[p.pos:] {
			r = dec
			size = len(string(dec))
			break
		}
	}
	p.pos += size
	return ommlRun(string(r))
}

func (p *ommlParser) parseUntilRight(depth int) (string, string) {
	var out strings.Builder
	end := ")"
	for p.pos < len(p.src) {
		p.skipSpaces()
		if strings.HasPrefix(p.src[p.pos:], `\right`) {
			p.pos += len(`\right`)
			p.skipSpaces()
			if p.pos < len(p.src) {
				if p.src[p.pos] == '.' {
					end = ""
					p.pos++
				} else if strings.HasPrefix(p.src[p.pos:], `\}`) {
					end = "}"
					p.pos += 2
				} else {
					end = string(p.src[p.pos])
					p.pos++
				}
			}
			break
		}
		atom := p.parseAtomWithScripts(depth)
		if atom == "" {
			break
		}
		out.WriteString(atom)
	}
	return out.String(), end
}

func (p *ommlParser) parseAtomWithScripts(depth int) string {
	base := p.parseBaseAtom(depth)
	if base == "" {
		return ""
	}
	var supXML, subXML string
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == '^' && supXML == "" {
			p.pos++
			supXML = p.parseScriptArg(depth)
			continue
		}
		if p.src[p.pos] == '_' && subXML == "" {
			p.pos++
			subXML = p.parseScriptArg(depth)
			continue
		}
		break
	}
	switch {
	case supXML != "" && subXML != "":
		return `<m:sSubSup><m:e>` + base + `</m:e><m:sub>` + subXML + `</m:sub><m:sup>` + supXML + `</m:sup></m:sSubSup>`
	case supXML != "":
		return `<m:sSup><m:e>` + base + `</m:e><m:sup>` + supXML + `</m:sup></m:sSup>`
	case subXML != "":
		return `<m:sSub><m:e>` + base + `</m:e><m:sub>` + subXML + `</m:sub></m:sSub>`
	default:
		return base
	}
}

func (p *ommlParser) parseExpr(depth int) string {
	if depth > 32 {
		return ommlRun(p.src[p.pos:])
	}
	var out strings.Builder
	for p.pos < len(p.src) {
		prev := p.pos
		atom := p.parseAtomWithScripts(depth)
		if atom != "" {
			out.WriteString(atom)
			continue
		}
		if p.pos == prev {
			p.pos++
		}
	}
	return out.String()
}
