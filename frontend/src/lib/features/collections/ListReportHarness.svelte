<script>
  import { useListReport } from './listReport.svelte.js';

  let { workspaceId, revision = 0 } = $props();
  const report = useListReport(
    () => ({ workspace_id: workspaceId, group_by: 'system:assignee', sum: 'story_points' }),
    () => revision
  );
</script>

{#if report.error}
  <button data-testid="retry" onclick={report.retry}>Retry</button>
{:else if report.result}
  <output data-testid="total">{report.result.total}</output>
  {#each report.result.groups as group (group.key)}
    <button data-testid="more" onclick={() => report.loadMore(group)}>{group.items.length}</button>
    <output data-testid={`rows-${group.key}`}>{group.items.map(item => item.id).join(',')}</output>
  {/each}
{/if}
