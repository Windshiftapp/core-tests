<script>
  let { children, widgetType } = $props();
</script>
<section data-testid={`overview-widget-${widgetType}`}>
  {@render children?.()}
</section>
