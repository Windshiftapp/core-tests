<script>
  // Test stub for the row-action DropdownMenu: exposes the action count and the
  // trigger marker the real component carries.
  let { items = [] } = $props();
</script>

<button type="button" data-testid="stub-actions" data-menu-trigger>{items.length}</button>
