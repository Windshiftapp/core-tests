<script>
  import Button from './Button.svelte';
  import Tooltip from './Tooltip.svelte';

  let { disabled = false, suppressOpen = false } = $props();
</script>

<Button id="test-run" title="Reason" {disabled}>Run</Button>

<Tooltip content="Hint" {suppressOpen} wrapperFocusable toggleOnClick>
  <span id="inner-target">Target</span>
</Tooltip>
