<script>
  import { setContext } from 'svelte';
  import StaticViewBackground from '../StaticViewBackground.svelte';
  import { VIEW_BACKGROUND_PANE_CONTEXT } from '../viewBackgroundPane.svelte.js';
  let { override = false, style = 'background: linear-gradient(red, blue);' } = $props();
  setContext(VIEW_BACKGROUND_PANE_CONTEXT, { view: 'test-view' });
</script>

<StaticViewBackground backgroundStyle={style} contextVars="--ctx-text: white;" testid="nested-background" {override}>
  <span>View content</span>
</StaticViewBackground>
