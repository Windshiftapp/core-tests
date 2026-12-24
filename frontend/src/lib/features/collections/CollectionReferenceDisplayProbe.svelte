<script>
  import { createCollectionReferenceDisplay } from './collectionReferenceDisplay.svelte.js';

  let { getSearchState } = $props();
  const display = createCollectionReferenceDisplay(getSearchState);
</script>

<span data-testid="reference-statuses">{display.statuses.map((s) => s.name).join('|')}</span>
<span data-testid="reference-categories">{display.statusCategories.map((s) => s.name).join('|')}</span>
<span data-testid="reference-priorities">{display.priorities.map((s) => s.name).join('|')}</span>
