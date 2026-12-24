<script>
  import { tick } from 'svelte';
  import Modal from '@core/lib/dialogs/Modal.svelte';
  import ModalHeader from '@core/lib/dialogs/ModalHeader.svelte';
  import ModalBackdrop from '@core/lib/components/ModalBackdrop.svelte';
  import BasePicker from '@core/lib/pickers/BasePicker.svelte';
  import Select from '@core/lib/components/Select.svelte';
  import CalendarDateField from '@core/lib/pickers/CalendarDateField.svelte';
  import ConfirmDialog from '@core/lib/dialogs/ConfirmDialog.svelte';
  import PortalModal from '@core/lib/dialogs/PortalModal.svelte';

  let open = $state(false);
  let child = $state(false);
  let empty = $state(false);
  let mounted = $state(true);
  let removeTrigger = $state(false);
  let trigger = $state(null);
  let submits = $state(0);
  let cancels = $state(0);
  let secondary = $state(0);
  let popupValue = $state('a');
  let primitive = $state(false);
  let layer = $state(false);
  let inline = $state(false);
  let noBackdrop = $state(false);
  let containerOnly = $state(false);
  let delayed = $state(false);
  let portalOpen = $state(false);
  let portalDark = $state(false);
  let portalBrand = $state(false);
  let customHeader = $state(false);
  let titleless = $state(false);
  let portalChild = $state(false);
  let portalCloses = $state(0);
  let submitDisabled = $state(false);
  let stack = $state('z-50');
  const stacks = ['z-50', 'z-60', 'z-[60]', 'z-[70]', 'z-[600]'];
  const options = [{ value: 'a', label: 'Alpha' }, { value: 'b', label: 'Beta' }];
  const items = [{ id: 1, name: 'Alpha' }, { id: 2, name: 'Beta' }];

  function show() { mounted = true; open = true; }
</script>

<main data-testid="background" aria-hidden="false">
  {#if !removeTrigger}<button bind:this={trigger} data-testid="open" onclick={show}>Open dialog</button>{/if}
  <button data-testid="background-next">Background next</button>
  <button data-testid="open-primitive" onclick={() => primitive = true}>Primitive</button>
  <button data-testid="inline-toggle" onclick={() => inline = !inline}>Inline</button>
  <button data-testid="no-backdrop-toggle" onclick={() => noBackdrop = !noBackdrop}>No backdrop</button>
  <button data-testid="container-toggle" onclick={() => containerOnly = !containerOnly}>Container only</button>
  <button data-testid="delay-toggle" onclick={() => delayed = !delayed}>Delay race</button>
  <button data-testid="race-picker" onclick={() => { delayed = true; show(); tick().then(() => document.getElementById('race-select')?.click()); }}>Open with picker</button>
  <button data-testid="race-child" onclick={() => { show(); tick().then(() => child = true); }}>Open with child</button>
  <button data-testid="portal-open" onclick={() => portalOpen = true}>Portal request</button>
  <button data-testid="portal-theme" onclick={() => portalDark = !portalDark}>Portal dark theme</button>
  <button data-testid="portal-brand" onclick={() => portalBrand = !portalBrand}>Portal branding</button>
  <button data-testid="portal-custom" onclick={() => customHeader = !customHeader}>Custom portal header</button>
  <button data-testid="portal-titleless" onclick={() => titleless = !titleless}>Title-less portal</button>
  <output data-testid="portal-count">{portalCloses}</output>
  <output data-testid="counts">{submits},{cancels},{secondary}</output>
  {#each stacks as layer, index}<button data-testid={`stack-${index}`} onclick={() => stack = layer}>{layer}</button>{/each}
</main>

{#snippet portalHeader()}<span>Custom report header</span>{/snippet}
<section data-ds-color-mode={portalDark ? 'dark' : 'light'} style={portalBrand ? '--ds-surface-raised: rgb(25, 48, 65); --ds-text: rgb(237, 241, 244);' : ''} data-testid="portal-scope">
  <PortalModal bind:isOpen={portalOpen} id="portal-flow" dataTestid="portal-dialog" title={titleless ? '' : 'Request help'}
    showHeader={!titleless} isDarkMode={!portalDark} header={customHeader ? portalHeader : undefined} ariaLabel={titleless ? 'Report details' : customHeader ? 'Custom report' : undefined}
    onClose={() => portalCloses++}>
    <input data-testid="portal-first" aria-label="Request title" />
    <button data-testid="portal-child-trigger" onclick={() => portalChild = true}>Nested request</button>
    <button data-testid="portal-last">Last portal action</button>
    <Modal bind:isOpen={portalChild} zIndexClass="z-[70]" dataTestid="portal-child" ariaLabel="Nested report">
      <button data-testid="portal-child-control">Child action</button>
    </Modal>
  </PortalModal>
</section>

{#if mounted}
  <Modal bind:isOpen={open} {inline} noBackdrop={noBackdrop} autoFocus={!containerOnly}
    dataTestid="parent" zIndexClass={noBackdrop ? 'z-50 !items-center !pt-0 setup-modal' : stack}
    {submitDisabled} onSubmit={() => submits++} onclose={() => cancels++}>
    <ModalHeader title="Parent dialog" showCloseButton={false} />
    <div style="padding: 20px; max-height: 55vh; overflow: auto;" data-testid="scroller">
      <input data-testid="first" aria-label="Name" />
      <Select id="flow-select" bind:value={popupValue} options={empty ? [] : options} />
      <BasePicker items={empty ? [] : items} inputTestid="combo" menuTestid="combo-menu" />
      <BasePicker {items} triggerTestid="popup-combobox" searchTestid="popup-search" menuTestid="popup-menu" keepOpenOnFooterTab>
        <button data-testid="popup-trigger">Picker with footer</button>
        {#snippet footer()}<button data-testid="popup-footer">Footer action</button>{/snippet}
      </BasePicker>
      <CalendarDateField calendarId="gregory" locale="en" dataTestid="date" />
      <button data-testid="toggle-empty" onclick={() => empty = !empty}>Empty menus</button>
      <button data-testid="child-trigger" onclick={() => child = true}>Child</button>
      <button data-testid="lower-trigger" onclick={() => layer = true}>Lower layer</button>
      <button data-testid="remove-trigger" onclick={() => removeTrigger = true}>Remove trigger</button>
      <button data-testid="unmount" onclick={() => mounted = false}>Unmount parent</button>
      <button data-testid="handoff" onclick={() => { open = false; primitive = true; }}>Replace dialog</button>
      <textarea data-testid="textarea" aria-label="Description"></textarea>
      <div contenteditable="true" data-testid="editor" tabindex="0">Editor</div>
      <form onsubmit={(event) => { event.preventDefault(); submits++; }}>
        <input data-testid="form-input" aria-label="Form input" />
        <button type="submit" data-testid="native-submit">Submit form</button>
      </form>
      <button data-testid="disable-submit" onclick={() => submitDisabled = !submitDisabled}>Toggle submission</button>
      <button data-testid="secondary" onclick={() => secondary++}>Secondary</button>
      <button data-testid="cancel" onclick={() => { cancels++; open = false; }}>Cancel</button>
      <div style="height: 600px;"></div>
      <button data-testid="last" style="position:fixed; bottom:20px; right:20px;">Fixed last</button>
    </div>
    {#if open && delayed}
      <Select id="race-select" options={options} />
    {/if}
    <ConfirmDialog bind:show={child} title="Child confirmation" testIdPrefix="child" oncancel={() => {}} onconfirm={() => { mounted = false; open = false; }} />
    <ModalBackdrop bind:show={layer} zIndex={40} portal dataTestid="lower" ariaLabel="Lower layer">
      <button data-testid="lower-control">Lower control</button>
    </ModalBackdrop>
  </Modal>
{/if}

<ModalBackdrop bind:show={primitive} ariaLabel="Primitive dialog" dataTestid="primitive" initialFocus={false} portal>
  <button data-testid="primitive-first">First</button>
  <button data-testid="primitive-last">Last</button>
</ModalBackdrop>
