<script>
  let { item, dataTestid, onclick, trailing } = $props();
</script>

<button data-testid={dataTestid} {onclick}>{item.title}</button>
{#if trailing}
  {@render trailing()}
{/if}
