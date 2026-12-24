<script>
  // Minimal stand-in for the real editor used by LazyMilkdownEditor tests. It
  // deliberately omits getMarkdown so the lazy wrapper's unavailability
  // fallback is exercised.
  let { content = $bindable(''), readonly = false } = $props();
</script>

<div data-testid="inner-milkdown-stub" data-content={content}>
  {readonly ? 'readonly' : 'edit'}
</div>
