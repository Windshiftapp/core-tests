<script>
  let { children } = $props();
</script>

<div data-testid="modal-backdrop">{@render children?.()}</div>
