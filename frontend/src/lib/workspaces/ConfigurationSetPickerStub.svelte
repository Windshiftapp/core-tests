<script>
  // Test stub: exposes the assigner's item list and onSelect callback so the
  // selection-driven migration flow can be exercised without the real picker.
  let { items = [], onSelect = () => {} } = $props();
</script>

{#each items as item (item.id)}
  <button
    type="button"
    data-testid={`config-set-option-${item.id}`}
    onclick={() => onSelect(item)}
  >
    {item.name}
  </button>
{/each}
