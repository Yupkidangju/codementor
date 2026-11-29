import { parse as parseYAML, stringify as stringifyYAML } from 'yaml';

export const READONLY_TOOL_OPTIONS = [
  'list_dir',
  'read_file',
  'search_text',
  'web_search',
  'web_extract',
  'read_skill',
  'read_skill_resource',
] as const;

const KNOWN_FRONTMATTER_KEYS = new Set([
  'name',
  'description',
  'license',
  'compatibility',
  'metadata',
  'allowed-tools',
]);

export interface ParsedRawSkill {
  ok: boolean;
  error?: string;
  name: string;
  description: string;
  license: string;
  compatibility: string;
  allowedTools: string[];
  extraAllowedTools: string[];
  metadata: Record<string, string> | null;
  body: string;
}

export interface ParseRawSkillOptions {
  allowUnknownKeys?: boolean;
}

export interface BuildSkillMarkdownFields {
  name: string;
  description: string;
  license?: string;
  compatibility?: string;
  allowedTools?: string[];
  extraAllowedTools?: string[];
  metadata?: Record<string, string> | null;
  body: string;
}

function emptyParsedError(error: string): ParsedRawSkill {
  return {
    ok: false,
    error,
    name: '',
    description: '',
    license: '',
    compatibility: '',
    allowedTools: [],
    extraAllowedTools: [],
    metadata: null,
    body: '',
  };
}

function isPlainObject(val: unknown): val is Record<string, unknown> {
  return typeof val === 'object' && val !== null && !Array.isArray(val);
}

function coerceScalarString(val: unknown, fieldName: string): { ok: true; value: string } | { ok: false; error: string } {
  if (val === undefined || val === null) {
    return { ok: true, value: '' };
  }
  if (typeof val === 'string' || typeof val === 'number' || typeof val === 'boolean') {
    return { ok: true, value: String(val).trim() };
  }
  return {
    ok: false,
    error: `Frontmatter '${fieldName}' 필드는 스칼라 값이어야 구조 편집으로 전환할 수 있습니다.`,
  };
}

function splitToolTokens(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((t) => t.trim())
    .filter(Boolean);
}

function parseAllowedToolsValue(
  raw: unknown
): { ok: true; known: string[]; extra: string[] } | { ok: false; error: string } {
  if (raw === undefined || raw === null) {
    return { ok: true, known: [], extra: [] };
  }
  const tokens: string[] = [];
  if (typeof raw === 'string') {
    tokens.push(...splitToolTokens(raw));
  } else if (Array.isArray(raw)) {
    for (const item of raw) {
      if (typeof item !== 'string' && typeof item !== 'number' && typeof item !== 'boolean') {
        return {
          ok: false,
          error: "Frontmatter 'allowed-tools' 배열 항목은 문자열이어야 합니다.",
        };
      }
      tokens.push(...splitToolTokens(String(item)));
    }
  } else {
    return {
      ok: false,
      error: "Frontmatter 'allowed-tools'는 공백 구분 문자열 또는 문자열 배열이어야 합니다.",
    };
  }

  const seen = new Set<string>();
  const known: string[] = [];
  const extra: string[] = [];
  const allowedSet = new Set<string>(READONLY_TOOL_OPTIONS);
  for (const tok of tokens) {
    if (seen.has(tok)) continue;
    seen.add(tok);
    if (allowedSet.has(tok)) known.push(tok);
    else extra.push(tok);
  }
  return { ok: true, known, extra };
}

function parseMetadataValue(
  raw: unknown
): { ok: true; value: Record<string, string> | null } | { ok: false; error: string } {
  if (raw === undefined || raw === null) {
    return { ok: true, value: null };
  }
  if (!isPlainObject(raw)) {
    return {
      ok: false,
      error: "Frontmatter 'metadata'는 key-value 맵(객체)이어야 합니다.",
    };
  }
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw)) {
    const cleanKey = k.trim();
    if (!cleanKey) continue;
    if (v === undefined || v === null) {
      out[cleanKey] = '';
    } else if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') {
      out[cleanKey] = String(v).trim();
    } else {
      return {
        ok: false,
        error: `Frontmatter 'metadata.${cleanKey}'에 중첩 객체·배열이 포함되어 있어 손실 없이 구조 편집으로 전환할 수 없습니다. SKILL.md 원문에서 편집하세요.`,
      };
    }
  }
  return { ok: true, value: Object.keys(out).length > 0 ? out : null };
}

export function parseRawSkillMarkdown(
  raw: string,
  options: ParseRawSkillOptions = {}
): ParsedRawSkill {
  const normalized = (raw || '').replace(/^\uFEFF/, '').replace(/\r\n/g, '\n');
  const lines = normalized.split('\n');
  if (lines.length < 3 || lines[0].trim() !== '---') {
    return emptyParsedError("SKILL.md 원문은 '---' YAML Frontmatter로 시작해야 합니다.");
  }

  let endIdx = -1;
  for (let i = 1; i < lines.length; i++) {
    if (lines[i].trim() === '---') {
      endIdx = i;
      break;
    }
  }
  if (endIdx < 0) {
    return emptyParsedError("닫히는 '---' YAML Frontmatter 구분자가 없습니다.");
  }

  const fmText = lines.slice(1, endIdx).join('\n');
  let doc: unknown;
  try {
    doc = parseYAML(fmText, { uniqueKeys: true });
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    return emptyParsedError(`YAML Frontmatter 구문 오류: ${msg}`);
  }

  if (doc === null || doc === undefined) {
    doc = {};
  }
  if (!isPlainObject(doc)) {
    return emptyParsedError('YAML Frontmatter 루트는 key-value 매핑이어야 합니다.');
  }

  if (!options.allowUnknownKeys) {
    const unknownKeys = Object.keys(doc).filter((k) => !KNOWN_FRONTMATTER_KEYS.has(k));
    if (unknownKeys.length > 0) {
      return emptyParsedError(
        `구조 편집에서 직접 다루지 않는 Frontmatter 키(${unknownKeys.join(', ')})가 있어 손실 방지를 위해 원문 편집을 유지합니다.`
      );
    }
  }

  const nameRes = coerceScalarString(doc['name'], 'name');
  if (!nameRes.ok) return emptyParsedError(nameRes.error);
  const descRes = coerceScalarString(doc['description'], 'description');
  if (!descRes.ok) return emptyParsedError(descRes.error);
  const licRes = coerceScalarString(doc['license'], 'license');
  if (!licRes.ok) return emptyParsedError(licRes.error);
  const compatRes = coerceScalarString(doc['compatibility'], 'compatibility');
  if (!compatRes.ok) return emptyParsedError(compatRes.error);

  const toolsRes = parseAllowedToolsValue(doc['allowed-tools']);
  if (!toolsRes.ok) return emptyParsedError(toolsRes.error);

  const metaRes = parseMetadataValue(doc['metadata']);
  if (!metaRes.ok) return emptyParsedError(metaRes.error);

  const body = lines.slice(endIdx + 1).join('\n').trim();
  return {
    ok: true,
    name: nameRes.value,
    description: descRes.value,
    license: licRes.value,
    compatibility: compatRes.value,
    allowedTools: toolsRes.known,
    extraAllowedTools: toolsRes.extra,
    metadata: metaRes.value,
    body,
  };
}

export function buildSkillMarkdown(fields: BuildSkillMarkdownFields): string {
  const fmObj: Record<string, unknown> = {
    name: (fields.name ?? '').trim(),
    description: (fields.description ?? '').trim(),
  };
  const lic = (fields.license ?? '').trim();
  if (lic !== '') {
    fmObj['license'] = lic;
  }
  const compat = (fields.compatibility ?? '').trim();
  if (compat !== '') {
    fmObj['compatibility'] = compat;
  }

  const seenTools = new Set<string>();
  const combinedTools: string[] = [];
  for (const tok of [...(fields.allowedTools ?? []), ...(fields.extraAllowedTools ?? [])]) {
    const clean = tok.trim();
    if (!clean || seenTools.has(clean)) continue;
    seenTools.add(clean);
    combinedTools.push(clean);
  }
  if (combinedTools.length > 0) {
    fmObj['allowed-tools'] = combinedTools.join(' ');
  }

  if (fields.metadata && Object.keys(fields.metadata).length > 0) {
    const cleanedMeta: Record<string, string> = {};
    for (const [k, v] of Object.entries(fields.metadata)) {
      const ck = k.trim();
      if (!ck) continue;
      cleanedMeta[ck] = String(v ?? '').trim();
    }
    if (Object.keys(cleanedMeta).length > 0) {
      fmObj['metadata'] = cleanedMeta;
    }
  }

  const yamlText = stringifyYAML(fmObj, { lineWidth: 0 }).trimEnd();
  const cleanBody = (fields.body ?? '').replace(/\r\n/g, '\n').trim();
  if (cleanBody !== '') {
    return `---\n${yamlText}\n---\n\n${cleanBody}\n`;
  }
  return `---\n${yamlText}\n---\n\n`;
}
