import { describe, expect, it } from 'vitest';
import {
  findForbiddenClosureAssets,
  findForbiddenEntryAssets,
} from './check-entry-assets.js';

function entryHTML(...assets) {
  return assets
    .map((asset) => `<script type="module" src="${asset}"></script>`)
    .join('\n');
}

describe('entry asset guard', () => {
  it('matches optional libraries on the module name, not the content hash', () => {
    const leaks = findForbiddenClosureAssets([
      './brand.svelte-D3_dBAFg.js',
      './d3-scale-ABCDEFGH.js',
      './react-dom-12345678.js',
    ]);

    expect(leaks).toEqual([
      { name: 'D3', asset: './d3-scale-ABCDEFGH.js' },
      { name: 'React', asset: './react-dom-12345678.js' },
    ]);
  });

  it('keeps detecting optional libraries loaded by index.html', () => {
    const leaks = findForbiddenEntryAssets(
      entryHTML(
        './_app/brand.svelte-D3_dBAFg.js',
        './_app/d3-scale-abcdefgh.js',
        './_app/react-dom-12345678.js'
      )
    );

    expect(leaks).toEqual([
      { name: 'D3', asset: './_app/d3-scale-abcdefgh.js' },
      { name: 'React', asset: './_app/react-dom-12345678.js' },
    ]);
  });

  it('still rejects optional shells in the initial entry', () => {
    const leaks = findForbiddenEntryAssets(entryHTML('./_app/MainApp-abcdefgh.js'));

    expect(leaks).toEqual([{ name: 'desktop shell', asset: './_app/MainApp-abcdefgh.js' }]);
  });
});
