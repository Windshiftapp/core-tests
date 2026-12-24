<script>
  let { itemId = null, workspaceId = null, isModal = false } = $props();
</script>

<div
  data-testid="item-detail"
  data-item-id={itemId}
  data-workspace-id={workspaceId}
  data-modal={isModal}
></div>
