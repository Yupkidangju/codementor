import { readFileSync, writeFileSync } from 'node:fs';
import { stripTypeScriptTypes } from 'node:module';
import vm from 'node:vm';
import assert from 'node:assert/strict';

import path from 'node:path';
import { pathToFileURL } from 'node:url';
const root = path.resolve(process.argv[2] || process.cwd());
const output = path.resolve(process.argv[3] || 'audit16_skill_ui_resource_results.json');
const base = pathToFileURL(path.join(root, 'frontend/src') + path.sep);
const app = readFileSync(new URL('App.svelte', base), 'utf8');
const settings = readFileSync(new URL('components/SettingsDrawer.svelte', base), 'utf8');
const modal = readFileSync(new URL('components/SkillAuthorModal.svelte', base), 'utf8');
const extract = (source, name) => {
  const match = source.match(new RegExp(`(?:async )?function ${name}\\([\\s\\S]*?\\n  }`));
  assert.ok(match, `missing exact product function ${name}`);
  return stripTypeScriptTypes(match[0]);
};
const editSkill = extract(settings, 'editSkill');
const openSkillAuthor = extract(app, 'openSkillAuthor');
const callback = app.match(/onOpenSkillAuthor=\{([^\n]+)\}/)?.[1];
const condition = modal.match(/\{#if (editingExisting && existingResources\.length > 0)\}/)?.[1];
assert.ok(callback && condition, 'product callback or render condition missing');
const detail = {
  meta: { name: 'audit16-ui-resource', description: 'Synthetic fixture', valid: true },
  body: '# Fixture', rawMarkdown: '---\nname: audit16-ui-resource\ndescription: Synthetic fixture\n---\n# Fixture',
  resources: [
    { relPath: 'references/rules.md', kind: 'reference', sizeBytes: 14 },
    { relPath: 'assets/template.txt', kind: 'asset', sizeBytes: 15 },
  ],
};

async function exercise(forwardingExpression) {
  return await vm.runInNewContext(`(async () => {
    let busy = false, errMsg = '', infoMsg = '';
    let skillAuthorDraft = null, skillAuthorEditingExisting = false;
    let skillAuthorExistingResources = [], skillAuthorOpen = false;
    let sentResources = -1;
    const bridge = { skills: { GetSkillDetail: async () => detail } };
    const extractErrorMessage = (err) => String(err);
    ${openSkillAuthor}
    const forwarding = ${forwardingExpression};
    const onOpenSkillAuthor = (...args) => {
      sentResources = args[2]?.length ?? 0;
      forwarding(...args);
    };
    ${editSkill}
    await editSkill(detail.meta.name);
    const editingExisting = skillAuthorEditingExisting;
    const existingResources = skillAuthorExistingResources;
    return {
      suppliedResources: detail.resources.length, sentResources,
      receivedResources: existingResources.length,
      editingExisting, modalOpen: skillAuthorOpen,
      resourceSectionVisible: ${condition}, errMsg,
    };
  })()`, { detail: structuredClone(detail) });
}

const actual = await exercise(callback);
// Control changes only the harness forwarding, never the inspected product source.
const control = await exercise('openSkillAuthor');
assert.equal(actual.errMsg, '');
assert.equal(actual.sentResources, 2);
assert.equal(control.receivedResources, 2);
assert.equal(control.resourceSectionVisible, true);
const result = {
  observation: 'Exact SettingsDrawer.editSkill, App.openSkillAuthor, App callback, and modal condition executed with a synthetic bridge. No rendered UI or native app claim.',
  productCallback: callback,
  actual, directForwardingControl: control,
  expected: { receivedResources: 2, resourceSectionVisible: true },
  contractPass: actual.receivedResources === 2 && actual.resourceSectionVisible === true,
};
writeFileSync(output, JSON.stringify(result, null, 2));
console.log(JSON.stringify(result, null, 2));
if (!result.contractPass) process.exitCode = 1;
