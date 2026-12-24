<script>
  import { useItemBulkSelection } from './useItemBulkSelection.svelte.js';

  let {
    items = [],
    scopeWorkspaceId = () => 1,
    onready,
    reload = () => {},
    labelNameLookup = () => [],
  } = $props();

  const selection = useItemBulkSelection({
    items: () => items,
    scopeWorkspaceId: () => scopeWorkspaceId(),
    reload: () => reload(),
    labelNameLookup: () => labelNameLookup(),
  });

  $effect(() => {
    onready(selection);
  });
</script>
