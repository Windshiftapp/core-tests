<script>
  // Test stub: lets the assigner's close handler be driven directly so the
  // post-migration state refresh can be asserted without the migration wizard.
  let { isVisible = false, configurationSet = null, onclose = null } = $props();
</script>

{#if isVisible}
  <div data-testid="migration-assistant" data-config-set-id={configurationSet?.id}>
    <button type="button" data-testid="migration-assistant-success" onclick={() => onclose?.({ success: true })}>
      success
    </button>
    <button type="button" data-testid="migration-assistant-cancel" onclick={() => onclose?.({ success: false, cancelled: true })}>
      cancel
    </button>
  </div>
{/if}
