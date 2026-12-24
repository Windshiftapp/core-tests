<script>
  import ListCellRenderer from './ListCellRenderer.svelte';
  import { provideCollectionReferenceDisplay } from './collectionReferenceDisplay.svelte.js';

  let { display, rowProps } = $props();
  provideCollectionReferenceDisplay(display);
</script>

<ListCellRenderer {...rowProps} />
