import assert from 'node:assert/strict';
import { buildSkillMarkdown, parseRawSkillMarkdown } from '../src/lib/skillMarkdown.ts';

// 1. Flow mapping metadata: {team: docs} round-trips cleanly raw -> form -> raw.
{
  const src = `---
name: audit-flow
description: Review notes
metadata: {team: docs}
---

Read the notes.
`;
  const parsed = parseRawSkillMarkdown(src);
  assert.equal(parsed.ok, true, parsed.error);
  assert.equal(parsed.name, 'audit-flow');
  assert.equal(parsed.description, 'Review notes');
  assert.deepEqual(parsed.metadata, { team: 'docs' });
  assert.equal(parsed.body, 'Read the notes.');

  const rebuilt = buildSkillMarkdown(parsed);
  const reparsed = parseRawSkillMarkdown(rebuilt);
  assert.equal(reparsed.ok, true, reparsed.error);
  assert.deepEqual(reparsed.metadata, { team: 'docs' });
  assert.equal(reparsed.body, 'Read the notes.');
}

// 2. Block mapping & multi-key quoted flow mapping preserve values cleanly.
{
  const srcBlock = `---
name: audit-block
description: |
  First line review.
  Second line detail.
license: MIT
compatibility: CodeMentor Read-Only
allowed-tools:
  - read_file
  - list_dir
metadata:
  team: docs
  owner: "platform:core"
  version: 2
---

Check errors carefully.
`;
  const pBlock = parseRawSkillMarkdown(srcBlock);
  assert.equal(pBlock.ok, true, pBlock.error);
  assert.deepEqual(pBlock.allowedTools, ['read_file', 'list_dir']);
  assert.deepEqual(pBlock.metadata, { team: 'docs', owner: 'platform:core', version: '2' });
  assert.ok(pBlock.description.includes('First line review.'));

  const roundTrip = parseRawSkillMarkdown(buildSkillMarkdown(pBlock));
  assert.equal(roundTrip.ok, true, roundTrip.error);
  assert.deepEqual(roundTrip.metadata, pBlock.metadata);
  assert.deepEqual(roundTrip.allowedTools, pBlock.allowedTools);
  assert.equal(roundTrip.license, 'MIT');
}

// 3. Extra allowed-tools tokens are preserved across form serialization.
{
  const srcExtra = `---
name: extra-tools
description: Preserve custom tools
allowed-tools: "read_file, custom_tool_x search_text"
---

Body here.
`;
  const pExtra = parseRawSkillMarkdown(srcExtra);
  assert.equal(pExtra.ok, true, pExtra.error);
  assert.deepEqual(pExtra.allowedTools, ['read_file', 'search_text']);
  assert.deepEqual(pExtra.extraAllowedTools, ['custom_tool_x']);
  const rebuilt = buildSkillMarkdown(pExtra);
  const reparsed = parseRawSkillMarkdown(rebuilt);
  assert.equal(reparsed.ok, true);
  assert.deepEqual(reparsed.allowedTools, ['read_file', 'search_text']);
  assert.deepEqual(reparsed.extraAllowedTools, ['custom_tool_x']);
}

// 4. Nested maps in metadata & unknown top-level keys fail closed when switching raw -> form.
{
  const nestedMeta = `---
name: nested-meta
description: Invalid nested metadata
metadata:
  nested:
    a: b
---

Body.
`;
  const resNested = parseRawSkillMarkdown(nestedMeta);
  assert.equal(resNested.ok, false);

  const unknownTop = `---
name: extra-frontmatter
description: Has custom frontmatter key
x-workflow-owner: sample-owner-47
---

Body.
`;
  const blockedInForm = parseRawSkillMarkdown(unknownTop, { allowUnknownKeys: false });
  assert.equal(blockedInForm.ok, false);

  const allowedInRawSave = parseRawSkillMarkdown(unknownTop, { allowUnknownKeys: true });
  assert.equal(allowedInRawSave.ok, true);
  assert.equal(allowedInRawSave.name, 'extra-frontmatter');
}

// 5. Invalid YAML syntax and missing closing --- fail cleanly.
{
  const badYaml = `---
name: [unclosed
description: oops
---

Body.
`;
  assert.equal(parseRawSkillMarkdown(badYaml).ok, false);
  assert.equal(parseRawSkillMarkdown('---\nname: no-close\n').ok, false);
}

console.log('skillMarkdown.ts YAML 1.2 round-trip verification PASS');
