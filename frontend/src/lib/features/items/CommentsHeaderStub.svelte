<script>
  // Lightweight stand-in for Comments in ItemDetailTabs tests: renders only
  // the injected header slot so the wiring can be asserted without mounting
  // the full comments thread.
  let { headerLeft } = $props();
</script>

<div data-testid="comments-section">
  {@render headerLeft?.()}
</div>
