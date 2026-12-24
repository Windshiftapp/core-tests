<script>
  let { itemId = null, workspaceId = null, isModal = false } = $props();
</script>

<div
  data-testid="personal-task-detail"
  data-item-id={itemId}
  data-workspace-id={workspaceId}
  data-modal={isModal}
></div>
