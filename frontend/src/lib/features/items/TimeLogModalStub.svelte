<script>
  // Expose the shared host's mode and item context without the full form.
  let { editingWorklog = null, defaultItemId = null } = $props();
</script>

<div data-testid="time-log-modal-stub" data-item-id={defaultItemId}>{editingWorklog ? 'edit' : 'create'}</div>
