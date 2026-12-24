<script>
  let { chartData = [] } = $props();
</script>
<output data-testid="overview-chart-data">{JSON.stringify(chartData.map(point => point.count))}</output>
