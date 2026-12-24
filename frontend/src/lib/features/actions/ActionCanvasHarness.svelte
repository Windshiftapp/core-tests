<script>
  import ActionCanvasNode from './shared/ActionCanvasNode.svelte';
  import { provideActionEditorContext } from './shared/actionEditorContext.js';
  let { data, editorData = {}, direction = 'horizontal' } = $props();
  provideActionEditorContext({
    get flowStore() { return { direction }; },
    getEditorData: () => editorData,
  });
</script>
<ActionCanvasNode id="test-node" type={data.nodeType} {data} />
