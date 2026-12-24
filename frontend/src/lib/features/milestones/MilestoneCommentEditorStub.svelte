<script>
  let { content = $bindable(''), readonly = false, testId = null } = $props();

  export function clear() {
    content = '';
  }

  export function focus() {}

  export function focusEnd() {}
</script>

{#if !readonly}
  <textarea data-testid={testId} bind:value={content}></textarea>
{/if}
