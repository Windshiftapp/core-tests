import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, it } from 'vitest';
import { checkFrontend } from './source-policy.js';

function findings(path, source) {
  const results = [];
  checkFrontend(path, source, (start, end, message) =>
    results.push([start, end, message.split('.')[0]])
  );
  return results;
}

const prose =
  'Express the behavior in code or a regression test; fix the cause rather than explaining a workaround';

it('distinguishes implementation prose from literals, types, and tool directives', () => {
  const source = [
    '/// <reference types="vite/client" />',
    '/** @type {string} */',
    'const url = `https://host/*path*/`; // trailing explanation',
    'const pattern = /\\/\\//;',
    '/* first line',
    '   last line */',
    'let x: number = 0;',
    '// biome-ignore lint/style/noVar: legacy global',
    'var y = x;',
    '// final explanation',
  ].join('\n');
  expect(findings('module.ts', source)).toEqual([
    [3, 3, prose],
    [5, 6, prose],
    [10, 10, prose],
  ]);
});

it('detects comments in Svelte scripts and markup without flagging markup in strings', () => {
  const source = [
    '<script>',
    'const message = "<!-- markup inside a string -->";',
    '// wait for DOM setup',
    '</script>',
    '<!-- svelte-ignore a11y_click_events_have_key_events -->',
    '<!-- shortcut-guard-exempt: recovery action, not a form submission -->',
    '<div><!-- redundant label --></div>',
  ].join('\n');
  expect(findings('Panel.svelte', source).sort((a, b) => a[0] - b[0])).toEqual([
    [3, 3, prose],
    [7, 7, prose],
  ]);
});

function stagedChange(onTestFinished) {
  const cwd = mkdtempSync(join(tmpdir(), 'source-policy-'));
  onTestFinished(() => rmSync(cwd, { recursive: true, force: true }));
  const guard = resolve(
    dirname(fileURLToPath(import.meta.url)),
    '../../scripts/check-source-policy.mjs'
  );
  const check = (...args) =>
    spawnSync(process.execPath, [guard, ...args], { cwd, encoding: 'utf8' });
  const git = (...args) => execFileSync('git', args, { cwd });
  const file = 'main.go';
  const write = (content) => writeFileSync(join(cwd, file), content);
  git('init', '-q');
  const base = 'package main\n// Entry is public.\nfunc Entry() {\n // legacy comment\n}\n';
  write(base);
  git('add', '.');
  git('-c', 'user.name=test', '-c', 'user.email=test@example.org', 'commit', '-qm', 'base');
  write(
    base
      .replace('// Entry is public.', '// Entry runs the check.')
      .replace('\n}', '\n // work around ordering\n _ = 0 //nolint:staticcheck\n}')
  );
  git('add', file);
  write(base);
  return { cwd, check, git };
}

it('checks staged lines independently of the working tree', ({ onTestFinished }) => {
  const { check } = stagedChange(onTestFinished);
  const staged = check('--staged');
  expect(staged.status).toBe(1);
  expect(staged.stderr.split('\n').filter(Boolean)).toEqual([
    expect.stringContaining('main.go:5:'),
  ]);
  expect(check().status).toBe(0);
});

it('includes untracked sources locally but only committed changes in a branch diff', ({
  onTestFinished,
}) => {
  const { cwd, check, git } = stagedChange(onTestFinished);
  git('-c', 'user.name=test', '-c', 'user.email=test@example.org', 'commit', '-qm', 'change');
  mkdirSync(join(cwd, 'frontend/src'), { recursive: true });
  writeFileSync(join(cwd, 'frontend/src/new.js'), '// paper over the race\n');
  const working = check();
  expect(working.status).toBe(1);
  expect(working.stderr).toContain('frontend/src/new.js:1:');
  const branch = check('--base', 'HEAD^');
  expect(branch.status).toBe(1);
  expect(branch.stderr).toContain('main.go:5:');
  expect(branch.stderr).not.toContain('frontend/src/new.js');
});
