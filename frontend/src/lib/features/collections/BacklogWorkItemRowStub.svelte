<script>
  // Test stub for WorkItemRow: exposes the row click plus the leading/trailing
  // snippets so BacklogItemRow's selection contract can be exercised.
  let { onclick = null, leading = null, trailing = null, dataTestid = undefined } = $props();
</script>

<!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
<div data-testid={dataTestid} onclick={onclick}>
  {#if leading}{@render leading()}{/if}
  {#if trailing}{@render trailing()}{/if}
</div>
