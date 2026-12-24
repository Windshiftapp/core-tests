import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { afterEach, expect, it } from 'vitest';

const directories = [];
afterEach(() => {
  for (const directory of directories.splice(0))
    rmSync(directory, { recursive: true, force: true });
});

function check(files) {
  const directory = mkdtempSync(path.join(tmpdir(), 'token-reference-'));
  directories.push(directory);
  for (const [name, source] of Object.entries(files))
    writeFileSync(path.join(directory, name), source);
  return spawnSync(process.execPath, ['scripts/check-design-tokens.js', '--src-dir', directory], {
    encoding: 'utf8',
  });
}

it('rejects unresolved references with their source location even when a fallback is supplied', () => {
  const result = check({ 'control.css': '.control { color: var(--ds-missing, red); }' });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain('control.css:1 --ds-missing');
});

it('accepts real static and runtime definitions instead of allowlisting names', () => {
  const result = check({
    'tokens.css': ':root { --ds-text: #123456; }',
    'brand.js': "element.style.setProperty('--ds-brand-color', color);",
    'control.css': '.control { color: var(--ds-text); background: var(--ds-brand-color); }',
  });
  expect(result.status).toBe(0);
  expect(result.stdout).toContain('reference guard passed');
});
