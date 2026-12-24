<script>
  import { toExternal } from '../../runtime/contextPath.js';

  let { content = '' } = $props();
</script>

<div data-testid="description-markdown-stub" data-content={content}>
  <a href="https://example.com/link" data-testid="description-link">
    external link
    <img src={toExternal('/api/attachments/6/download')} alt="Linked chart" />
  </a>
  <img src={toExternal('/api/v2/attachments/5/content')} alt="Screenshot" />
  <img src={toExternal('/api/attachments/7/download')} alt="Imported diagram" />
  <span data-testid="description-plain-text">plain text</span>
</div>
