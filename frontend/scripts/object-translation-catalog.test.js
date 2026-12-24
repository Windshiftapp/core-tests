import { execFileSync } from 'node:child_process';
import {
  copyFileSync,
  cpSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { afterEach, expect, it } from 'vitest';

const directories = [];
afterEach(() => {
  for (const directory of directories.splice(0))
    rmSync(directory, { recursive: true, force: true });
});

function catalogFixture({ allLocales = false } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'object-translation-catalog-'));
  directories.push(root);
  const locales = join(root, 'frontend/src/lib/locales');
  const script = join(root, 'scripts/generate-object-translation-catalog.mjs');
  const output = join(root, 'internal/objecttranslation/system_catalog_generated.go');
  mkdirSync(join(root, 'scripts'));
  mkdirSync(join(root, 'internal/objecttranslation'), { recursive: true });
  writeFileSync(join(root, 'package.json'), '{"type":"module"}');
  const source = resolve('src/lib/locales');
  if (allLocales) {
    cpSync(source, locales, { recursive: true });
  } else {
    cpSync(join(source, 'en'), join(locales, 'en'), { recursive: true });
    copyFileSync(join(source, 'createLocale.js'), join(locales, 'createLocale.js'));
  }
  copyFileSync(resolve('../scripts/generate-object-translation-catalog.mjs'), script);
  return {
    locales,
    generate() {
      execFileSync(process.execPath, [script], { cwd: root, stdio: 'pipe' });
      return readFileSync(output, 'utf8');
    },
  };
}

it('ships object translations for every locale catalog', () => {
  const fixture = catalogFixture({ allLocales: true });
  const expected = readdirSync(fixture.locales, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .sort();
  const generated = fixture.generate();
  const locales = [
    ...new Set([...generated.matchAll(/Locale: "([^"]+)"/g)].map((match) => match[1])),
  ];
  expect(locales).toEqual(expected);
});

it('includes a newly added locale on regeneration with deterministic output', () => {
  const fixture = catalogFixture();
  const original = fixture.generate();
  const added = join(fixture.locales, 'qaa');
  mkdirSync(added);
  writeFileSync(
    join(added, 'index.js'),
    "import en from '../en/index.js'; export default { ...en, priorities: { ...en.priorities, high: 'Fixture priority' } };"
  );
  writeFileSync(join(added, 'workflows.js'), "export { default } from '../en/workflows.js';");

  const generated = fixture.generate();
  expect(original).not.toContain('Locale: "qaa"');
  expect(
    generated
      .split('\n')
      .find((line) => line.includes('BuiltinKey: "high"') && line.includes('Locale: "qaa"'))
      ?.trim()
  ).toBe(
    '{ObjectType: "priority", BuiltinKey: "high", Field: "name", Locale: "qaa", Value: "Fixture priority"},'
  );
  expect(fixture.generate()).toBe(generated);
});
