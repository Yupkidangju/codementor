const SUPERSCRIPT_MAP: Record<string, string> = {
  '0': '⁰',
  '1': '¹',
  '2': '²',
  '3': '³',
  '4': '⁴',
  '5': '⁵',
  '6': '⁶',
  '7': '⁷',
  '8': '⁸',
  '9': '⁹',
  '+': '⁺',
  '-': '⁻',
  '=': '⁼',
  '(': '⁽',
  ')': '⁾',
  n: 'ⁿ',
  i: 'ⁱ',
};

const SUBSCRIPT_MAP: Record<string, string> = {
  '0': '₀',
  '1': '₁',
  '2': '₂',
  '3': '₃',
  '4': '₄',
  '5': '₅',
  '6': '₆',
  '7': '₇',
  '8': '₈',
  '9': '₉',
  '+': '₊',
  '-': '₋',
  '=': '₌',
  '(': '₍',
  ')': '₎',
  a: 'ₐ',
  e: 'ₑ',
  h: 'ₕ',
  i: 'ᵢ',
  j: 'ⱼ',
  k: 'ₖ',
  l: 'ₗ',
  m: 'ₘ',
  n: 'ₙ',
  o: 'ₒ',
  p: 'ₚ',
  r: 'ᵣ',
  s: 'ₛ',
  t: 'ₜ',
  u: 'ᵤ',
  v: 'ᵥ',
  x: 'ₓ',
};

const TEX_COMMANDS: Record<string, string> = {
  alpha: 'α',
  beta: 'β',
  gamma: 'γ',
  delta: 'δ',
  epsilon: 'ε',
  varepsilon: 'ε',
  zeta: 'ζ',
  eta: 'η',
  theta: 'θ',
  vartheta: 'ϑ',
  iota: 'ι',
  kappa: 'κ',
  lambda: 'λ',
  mu: 'μ',
  nu: 'ν',
  xi: 'ξ',
  pi: 'π',
  rho: 'ρ',
  sigma: 'σ',
  tau: 'τ',
  upsilon: 'υ',
  phi: 'φ',
  varphi: 'ϕ',
  chi: 'χ',
  psi: 'ψ',
  omega: 'ω',
  Gamma: 'Γ',
  Delta: 'Δ',
  Theta: 'Θ',
  Lambda: 'Λ',
  Xi: 'Ξ',
  Pi: 'Π',
  Sigma: 'Σ',
  Phi: 'Φ',
  Psi: 'Ψ',
  Omega: 'Ω',
  pm: '±',
  mp: '∓',
  times: '×',
  div: '÷',
  cdot: '·',
  ast: '∗',
  star: '⋆',
  le: '≤',
  leq: '≤',
  ge: '≥',
  geq: '≥',
  ne: '≠',
  neq: '≠',
  approx: '≈',
  equiv: '≡',
  sim: '∼',
  propto: '∝',
  infty: '∞',
  partial: '∂',
  nabla: '∇',
  sum: '∑',
  prod: '∏',
  int: '∫',
  iint: '∬',
  iiint: '∭',
  oint: '∮',
  in: '∈',
  notin: '∉',
  subset: '⊂',
  subseteq: '⊆',
  supset: '⊃',
  supseteq: '⊇',
  cup: '∪',
  cap: '∩',
  emptyset: '∅',
  forall: '∀',
  exists: '∃',
  neg: '¬',
  land: '∧',
  lor: '∨',
  to: '→',
  rightarrow: '→',
  leftarrow: '←',
  leftrightarrow: '↔',
  Rightarrow: '⇒',
  Leftarrow: '⇐',
  Leftrightarrow: '⇔',
  mapsto: '↦',
  degree: '°',
  circ: '°',
  angle: '∠',
  perp: '⊥',
  parallel: '∥',
  dots: '…',
  ldots: '…',
  cdots: '⋯',
  quad: ' ',
  qquad: '  ',
  sin: 'sin',
  cos: 'cos',
  tan: 'tan',
  log: 'log',
  ln: 'ln',
  exp: 'exp',
  lim: 'lim',
  max: 'max',
  min: 'min',
  sup: 'sup',
  inf: 'inf',
};

function readGroupOrAtom(src: string, startIdx: number): { content: string; nextIdx: number } {
  let i = startIdx;
  while (i < src.length && /\s/.test(src[i])) i++;
  if (i >= src.length) return { content: '', nextIdx: i };

  if (src[i] === '{') {
    let depth = 0;
    const begin = i + 1;
    while (i < src.length) {
      if (src[i] === '\\' && i + 1 < src.length) {
        i += 2;
        continue;
      }
      if (src[i] === '{') depth++;
      else if (src[i] === '}') {
        depth--;
        if (depth === 0) {
          return { content: src.slice(begin, i), nextIdx: i + 1 };
        }
      }
      i++;
    }
    return { content: src.slice(begin), nextIdx: src.length };
  }

  if (src[i] === '\\') {
    const m = src.slice(i).match(/^\\[A-Za-z]+|^\\./);
    if (m) return { content: m[0], nextIdx: i + m[0].length };
  }
  return { content: src[i], nextIdx: i + 1 };
}

function readBracketGroup(src: string, startIdx: number): { content: string; nextIdx: number } | null {
  let i = startIdx;
  while (i < src.length && /\s/.test(src[i])) i++;
  if (i >= src.length || src[i] !== '[') return null;
  const end = src.indexOf(']', i + 1);
  if (end < 0) return null;
  return { content: src.slice(i + 1, end), nextIdx: end + 1 };
}

function mapScriptChars(text: string, table: Record<string, string>): string | null {
  if (!text) return '';
  let out = '';
  for (const ch of text) {
    const mapped = table[ch];
    if (!mapped) return null;
    out += mapped;
  }
  return out;
}

function needsParensForFraction(expr: string): boolean {
  const t = expr.trim();
  if (!t) return false;
  if (/^[A-Za-z0-9\u0370-\u03FF⁰¹²³⁴⁵⁶⁷⁸⁹₀₁₂₃₄₅₆₇₈₉]+$/.test(t)) return false;
  if (t.startsWith('(') && t.endsWith(')')) return false;
  return /[+\-*/=<> ]/.test(t);
}

function formatTexSegment(tex: string): string {
  let out = '';
  let i = 0;
  while (i < tex.length) {
    const ch = tex[i];
    if (ch === '\\') {
      const next = tex[i + 1] ?? '';
      if (next === '{' || next === '}' || next === '$' || next === '%' || next === '&' || next === '_' || next === '#') {
        out += next;
        i += 2;
        continue;
      }
      if (next === ',' || next === ';' || next === ':' || next === '!' || next === ' ') {
        out += next === '!' ? '' : ' ';
        i += 2;
        continue;
      }
      if (next === '\\') {
        out += '; ';
        i += 2;
        continue;
      }
      const cmdMatch = tex.slice(i + 1).match(/^[A-Za-z]+/);
      if (!cmdMatch) {
        i += 1;
        continue;
      }
      const cmd = cmdMatch[0];
      i += 1 + cmd.length;

      if (cmd === 'left' || cmd === 'right' || cmd === 'big' || cmd === 'Big' || cmd === 'bigg' || cmd === 'Bigg') {
        while (i < tex.length && /\s/.test(tex[i])) i++;
        if (i < tex.length && tex[i] === '.') {
          i++;
        } else if (tex.slice(i).startsWith('\\{')) {
          out += '{';
          i += 2;
        } else if (tex.slice(i).startsWith('\\}')) {
          out += '}';
          i += 2;
        } else if (i < tex.length) {
          out += tex[i];
          i++;
        }
        continue;
      }

      if (cmd === 'frac' || cmd === 'dfrac' || cmd === 'tfrac') {
        const num = readGroupOrAtom(tex, i);
        const den = readGroupOrAtom(tex, num.nextIdx);
        i = den.nextIdx;
        const nTxt = formatTexSegment(num.content);
        const dTxt = formatTexSegment(den.content);
        const nWrapped = needsParensForFraction(nTxt) ? `(${nTxt})` : nTxt;
        const dWrapped = needsParensForFraction(dTxt) ? `(${dTxt})` : dTxt;
        out += `${nWrapped}/${dWrapped}`;
        continue;
      }

      if (cmd === 'sqrt') {
        const deg = readBracketGroup(tex, i);
        const rad = readGroupOrAtom(tex, deg ? deg.nextIdx : i);
        i = rad.nextIdx;
        const inner = formatTexSegment(rad.content);
        if (deg && deg.content.trim()) {
          const degTxt = formatTexSegment(deg.content);
          const sup = mapScriptChars(degTxt, SUPERSCRIPT_MAP);
          out += `${sup ?? `${degTxt}th `}√(${inner})`;
        } else {
          out += `√(${inner})`;
        }
        continue;
      }

      if (cmd === 'text' || cmd === 'mathrm' || cmd === 'mathbf' || cmd === 'mathit' || cmd === 'mathsf' || cmd === 'operatorname') {
        const grp = readGroupOrAtom(tex, i);
        i = grp.nextIdx;
        out += formatTexSegment(grp.content);
        continue;
      }

      const accentFnMap: Record<string, string> = {
        hat: 'hat',
        widehat: 'hat',
        bar: 'bar',
        overline: 'overline',
        underline: 'underline',
        tilde: 'tilde',
        widetilde: 'tilde',
        vec: 'vec',
        dot: 'dot',
        ddot: 'ddot',
        check: 'check',
        breve: 'breve',
        acute: 'acute',
        grave: 'grave',
      };
      if (Object.prototype.hasOwnProperty.call(accentFnMap, cmd)) {
        const grp = readGroupOrAtom(tex, i);
        i = grp.nextIdx;
        out += `${accentFnMap[cmd]}(${formatTexSegment(grp.content)})`;
        continue;
      }

      if (Object.prototype.hasOwnProperty.call(TEX_COMMANDS, cmd)) {
        const sym = TEX_COMMANDS[cmd];
        const prev = out[out.length - 1] ?? '';
        if (/^[a-z]{2,}$/i.test(sym) && prev && !/[\s([{=+\-*/]/.test(prev)) {
          out += ` ${sym}`;
        } else {
          out += sym;
        }
        continue;
      }

      let braceScan = i;
      while (braceScan < tex.length && /\s/.test(tex[braceScan])) braceScan++;
      if (tex[braceScan] === '{') {
        const grp = readGroupOrAtom(tex, braceScan);
        i = grp.nextIdx;
        out += `\\${cmd}(${formatTexSegment(grp.content)})`;
      } else {
        out += `\\${cmd}`;
      }
      continue;
    }

    if (ch === '^' || ch === '_') {
      const grp = readGroupOrAtom(tex, i + 1);
      i = grp.nextIdx;
      const formatted = formatTexSegment(grp.content);
      const mapped = mapScriptChars(formatted, ch === '^' ? SUPERSCRIPT_MAP : SUBSCRIPT_MAP);
      if (mapped !== null) {
        out += mapped;
      } else {
        out += formatted.length > 1 ? `${ch}(${formatted})` : `${ch}${formatted}`;
      }
      continue;
    }

    if (ch === '{' || ch === '}') {
      i++;
      continue;
    }

    if (/\s/.test(ch)) {
      if (out.length > 0 && !out.endsWith(' ')) {
        out += ' ';
      }
      i++;
      continue;
    }

    out += ch;
    i++;
  }
  return out.replace(/\s+/g, ' ').trim();
}

/** Converts a raw TeX expression (from `data-math-tex` / KaTeX annotation) into readable Unicode plain text. */
export function formatTexForPlainText(rawTex: string): string {
  const cleaned = String(rawTex ?? '')
    .replace(/^\$\$([\s\S]*)\$\$$/, '$1')
    .replace(/^\$([\s\S]*)\$$/, '$1')
    .replace(/^\\\[([\s\S]*)\\\]$/, '$1')
    .replace(/^\\\(([\s\S]*)\\\)$/, '$1')
    .trim();
  if (!cleaned) return '';
  return formatTexSegment(cleaned);
}
