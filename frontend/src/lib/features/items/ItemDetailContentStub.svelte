<script>
  // Expose the displayed item and its log-time action without the full tabs.
  let { item, onlogTime } = $props();
</script>

<div data-testid="item-detail-ready">{item?.title ?? ''}</div>
<button data-testid="item-detail-log-time" onclick={onlogTime}>Log time</button>
