<script>
  import { onDestroy } from 'svelte';

  // Test stand-in for the rich-text editor. Mirrors the real editor's contract:
  // `content` is the live document, `getMarkdown()` serializes it, and
  // `onContentChange` is debounced like Milkdown's markdownUpdated listener.
  // Read-only mode also renders `[text](url)` links as anchors, like the real
  // editor, so callers can assert link handling.
  let {
    content = $bindable(''),
    readonly = false,
    testId = null,
    onContentChange = null,
  } = $props();

  let timer = null;
  let input = $state(null);

  export function focusEnd() {
    input?.focus();
    input?.setSelectionRange(input.value.length, input.value.length);
  }

  function handleInput(event) {
    content = event.currentTarget.value;
    clearTimeout(timer);
    timer = setTimeout(() => onContentChange?.(content), 200);
  }

  export function getMarkdown() {
    return content || '';
  }

  // Split the document into plain-text and link segments for read-only display.
  const segments = $derived.by(() => {
    const text = String(content ?? '');
    const pattern = /\[([^\]]+)\]\(([^)]+)\)/g;
    const out = [];
    let last = 0;
    for (const match of text.matchAll(pattern)) {
      if (match.index > last) out.push({ text: text.slice(last, match.index) });
      out.push({ text: match[1], href: match[2] });
      last = match.index + match[0].length;
    }
    if (last < text.length) out.push({ text: text.slice(last) });
    return out;
  });

  onDestroy(() => clearTimeout(timer));
</script>

{#if readonly}
  <div
    data-testid={testId ? `${testId}-readonly` : 'richtext-readonly'}
    data-content={content}
  >{#each segments as segment}{#if segment.href}<a href={segment.href}>{segment.text}</a>{:else}{segment.text}{/if}{/each}</div>
{:else}
  <textarea bind:this={input} data-testid={testId ?? 'richtext-editor'} value={content} oninput={handleInput}></textarea>
{/if}
