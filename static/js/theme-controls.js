// Shared application controls. Native form elements remain the source of truth,
// while every visible picker is rendered with the Baby Tracker theme.
(function () {
    'use strict';

    const popover = document.createElement('div');
    popover.className = 'ui-popover-layer';
    popover.hidden = true;
    popover.id = 'theme-control-popover';
    document.body.appendChild(popover);

    let activeTrigger = null;
    let activeControl = null;
    let activePlacement = null;
    let closeActivePopover = null;
    let repositionFrame = 0;
    let idCounter = 0;
    const datePickerWidth = 320;

    const nativeSelectValue = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
    const nativeInputValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
    const refreshQueue = new Set();
    let refreshScheduled = false;
    let lunarMonthFormatter = null;
    let lunarDayFormatter = null;
    const lunarDayNames = [
        '',
        '初一', '初二', '初三', '初四', '初五', '初六', '初七', '初八', '初九', '初十',
        '十一', '十二', '十三', '十四', '十五', '十六', '十七', '十八', '十九', '二十',
        '廿一', '廿二', '廿三', '廿四', '廿五', '廿六', '廿七', '廿八', '廿九', '三十',
    ];

    function nextId(prefix) {
        idCounter += 1;
        return `${prefix}-${idCounter}`;
    }

    function icon(name, className) {
        const node = document.createElement('i');
        node.dataset.lucide = name;
        node.className = className || 'ui-control-icon';
        node.setAttribute('aria-hidden', 'true');
        return node;
    }

    function refreshIcons(root) {
        if (window.lucide && typeof window.lucide.createIcons === 'function') {
            window.lucide.createIcons();
        }
    }

    function associatedLabels(control) {
        const labels = new Set(Array.from(control.labels || []));
        const parent = control.parentElement;
        if (parent) {
            const nearby = parent.querySelector(':scope > label, :scope > .field-label');
            if (nearby) labels.add(nearby);
        }
        return Array.from(labels).filter(label => !label.contains(control));
    }

    function controlLabel(control, fallback) {
        const labels = associatedLabels(control)
            .map(label => label.textContent.trim())
            .filter(Boolean);
        if (labels.length) return labels.join(' ');
        return control.getAttribute('aria-label') || control.getAttribute('title') || fallback;
    }

    function moveClasses(control, wrapper) {
        const classes = Array.from(control.classList).filter(className => className !== 'input-field');
        if (classes.length) wrapper.classList.add(...classes);
        control.className = 'ui-native-control';
    }

    function labelIds(control) {
        return associatedLabels(control).map(label => {
            if (!label.id) label.id = nextId('ui-label');
            return label.id;
        });
    }

    function applyAccessibleName(trigger, control, fallback) {
        const ids = labelIds(control);
        if (ids.length) {
            trigger.setAttribute('aria-labelledby', ids.join(' '));
            return;
        }
        trigger.setAttribute('aria-label', controlLabel(control, fallback));
    }

    function bindAssociatedLabels(control, trigger, labels) {
        (labels || associatedLabels(control)).forEach(label => {
            label.addEventListener('click', event => {
                if (event.target.closest('button, a, input, select, textarea')) return;
                event.preventDefault();
                focusWithoutScroll(trigger);
                trigger.click();
            });
        });
    }

    function focusWithoutScroll(element) {
        if (!element || typeof element.focus !== 'function') return;
        try {
            element.focus({ preventScroll: true });
        } catch {
            element.focus();
        }
    }

    function positionPopover(trigger, placement = {}) {
        const margin = 8;
        const gap = 6;
        const rect = trigger.getBoundingClientRect();
        const viewportWidth = window.innerWidth;
        const viewportHeight = window.innerHeight;
        const preferredWidth = Number(placement.width) || 0;
        const minimumWidth = Number(placement.minimumWidth) || 0;
        const targetWidth = preferredWidth || Math.max(rect.width, minimumWidth);
        const width = Math.min(
            targetWidth,
            viewportWidth - margin * 2
        );
        popover.style.width = `${Math.round(width)}px`;
        popover.style.minWidth = '0';
        popover.style.maxWidth = `calc(100vw - ${margin * 2}px)`;
        popover.style.left = '0px';
        popover.style.top = '0px';

        // Layout dimensions stay stable while the entrance scale animation runs.
        const computedWidth = popover.offsetWidth;
        const height = popover.offsetHeight;
        let left = rect.left;
        let top = rect.bottom + gap;

        if (left + computedWidth > viewportWidth - margin) {
            left = viewportWidth - computedWidth - margin;
        }
        left = Math.max(margin, left);

        if (top + height > viewportHeight - margin && rect.top - height - gap >= margin) {
            top = rect.top - height - gap;
        } else {
            top = Math.min(top, viewportHeight - height - margin);
        }
        top = Math.max(margin, top);

        popover.style.left = `${Math.round(left)}px`;
        popover.style.top = `${Math.round(top)}px`;
    }

    function triggerIsVisible(trigger) {
        const rect = trigger.getBoundingClientRect();
        const viewport = window.visualViewport;
        const left = viewport?.offsetLeft || 0;
        const top = viewport?.offsetTop || 0;
        const right = left + (viewport?.width || window.innerWidth);
        const bottom = top + (viewport?.height || window.innerHeight);
        return rect.right >= left && rect.left <= right && rect.bottom >= top && rect.top <= bottom;
    }

    function repositionActivePopover() {
        if (popover.hidden || !activeTrigger) return;
        if (!document.contains(activeTrigger) || !triggerIsVisible(activeTrigger)) {
            closePopover();
            return;
        }
        positionPopover(activeTrigger, activePlacement || {});
    }

    function schedulePopoverReposition() {
        if (popover.hidden || !activeTrigger || repositionFrame) return;
        repositionFrame = requestAnimationFrame(() => {
            repositionFrame = 0;
            repositionActivePopover();
        });
    }

    function closePopover({ restoreFocus = false } = {}) {
        if (closeActivePopover) closeActivePopover();
        const trigger = activeTrigger;
        if (repositionFrame) {
            cancelAnimationFrame(repositionFrame);
            repositionFrame = 0;
        }
        popover.hidden = true;
        popover.replaceChildren();
        popover.removeAttribute('role');
        activeTrigger = null;
        activeControl = null;
        activePlacement = null;
        closeActivePopover = null;
        if (trigger) {
            trigger.setAttribute('aria-expanded', 'false');
            trigger.classList.remove('is-open');
        }
        if (restoreFocus && trigger && document.contains(trigger)) focusWithoutScroll(trigger);
    }

    function openPopover(trigger, control, content, options = {}) {
        if (activeTrigger === trigger && !popover.hidden) {
            closePopover({ restoreFocus: true });
            return;
        }
        closePopover();

        activeTrigger = trigger;
        activeControl = control;
        activePlacement = {
            width: options.width,
            minimumWidth: options.minimumWidth,
        };
        closeActivePopover = options.onClose || null;
        trigger.setAttribute('aria-expanded', 'true');
        trigger.classList.add('is-open');
        popover.replaceChildren(content);
        popover.hidden = false;
        if (options.role) popover.setAttribute('role', options.role);
        refreshIcons(popover);
        positionPopover(trigger, activePlacement);

        const focusTarget = options.focusTarget || popover.querySelector('button:not(:disabled), [tabindex="0"]');
        if (focusTarget) requestAnimationFrame(() => focusWithoutScroll(focusTarget));
    }

    function setNativeValue(control, value) {
        const descriptor = control instanceof HTMLSelectElement ? nativeSelectValue : nativeInputValue;
        if (descriptor && descriptor.set) descriptor.set.call(control, value);
        else control.value = value;
        control.dispatchEvent(new Event('input', { bubbles: true }));
        control.dispatchEvent(new Event('change', { bubbles: true }));
    }

    function queueRefresh(control) {
        if (!control || !control.dataset.uiEnhanced) return;
        refreshQueue.add(control);
        if (refreshScheduled) return;
        refreshScheduled = true;
        queueMicrotask(() => {
            refreshScheduled = false;
            const controls = Array.from(refreshQueue);
            refreshQueue.clear();
            controls.forEach(item => {
                if (item.dataset.uiEnhanced === 'select') syncSelect(item);
                if (item.dataset.uiEnhanced === 'multiple') syncMultiSelect(item);
                if (item.dataset.uiEnhanced === 'date') syncDate(item);
                if (item.dataset.uiEnhanced === 'time') syncTime(item);
                if (item.dataset.uiEnhanced === 'file') syncFile(item);
                if (item.dataset.uiEnhanced === 'color') syncColor(item);
            });
        });
    }

    // Programmatic value changes are common in the page scripts. Keep the
    // themed trigger in sync without requiring every call site to know about it.
    if (nativeSelectValue && nativeSelectValue.get && nativeSelectValue.set) {
        Object.defineProperty(HTMLSelectElement.prototype, 'value', {
            configurable: true,
            enumerable: nativeSelectValue.enumerable,
            get: nativeSelectValue.get,
            set(value) {
                nativeSelectValue.set.call(this, value);
                queueRefresh(this);
            },
        });
    }

    if (nativeInputValue && nativeInputValue.get && nativeInputValue.set) {
        Object.defineProperty(HTMLInputElement.prototype, 'value', {
            configurable: true,
            enumerable: nativeInputValue.enumerable,
            get: nativeInputValue.get,
            set(value) {
                nativeInputValue.set.call(this, value);
                queueRefresh(this);
            },
        });
    }

    function syncSelect(select) {
        const wrapper = select.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-select-trigger');
        const value = wrapper.querySelector('.ui-control-value');
        if (!trigger || !value) return;
        const selected = select.selectedOptions && select.selectedOptions[0];
        const label = selected ? selected.textContent.trim() : '';
        value.textContent = label || select.getAttribute('data-placeholder') || '请选择';
        value.classList.toggle('is-placeholder', !label || selected.disabled || selected.value === '');
        trigger.disabled = select.disabled;
        wrapper.classList.toggle('is-disabled', select.disabled);
        trigger.setAttribute('aria-expanded', String(activeTrigger === trigger && !popover.hidden));
    }

    function buildSelectMenu(select, trigger) {
        const menu = document.createElement('div');
        menu.className = 'ui-select-list';
        menu.setAttribute('role', 'listbox');
        menu.setAttribute('aria-label', controlLabel(select, '选项'));

        const options = Array.from(select.options);
        options.forEach((option, index) => {
            const item = document.createElement('button');
            item.type = 'button';
            item.className = 'ui-select-option';
            item.setAttribute('role', 'option');
            item.setAttribute('aria-selected', String(index === select.selectedIndex));
            item.disabled = option.disabled;
            item.textContent = option.textContent.trim();
            item.dataset.optionIndex = String(index);
            item.addEventListener('click', () => {
                select.selectedIndex = index;
                select.dispatchEvent(new Event('input', { bubbles: true }));
                select.dispatchEvent(new Event('change', { bubbles: true }));
                syncSelect(select);
                closePopover({ restoreFocus: true });
            });
            menu.appendChild(item);
        });

        menu.addEventListener('keydown', event => {
            const items = Array.from(menu.querySelectorAll('.ui-select-option:not(:disabled)'));
            const current = document.activeElement;
            const index = items.indexOf(current);
            if (event.key === 'ArrowDown') {
                event.preventDefault();
                items[Math.min(items.length - 1, index + 1)]?.focus();
            } else if (event.key === 'ArrowUp') {
                event.preventDefault();
                items[Math.max(0, index <= 0 ? 0 : index - 1)]?.focus();
            } else if (event.key === 'Home') {
                event.preventDefault();
                items[0]?.focus();
            } else if (event.key === 'End') {
                event.preventDefault();
                items[items.length - 1]?.focus();
            } else if (event.key === 'Tab') {
                closePopover({ restoreFocus: true });
            }
        });
        return menu;
    }

    function openSelect(select, trigger) {
        const menu = buildSelectMenu(select, trigger);
        const selected = menu.querySelector('[aria-selected="true"]:not(:disabled)');
        const first = menu.querySelector('.ui-select-option:not(:disabled)');
        const fragment = document.createDocumentFragment();
        const title = document.createElement('div');
        title.className = 'ui-popover-title';
        title.textContent = controlLabel(select, '选择');
        fragment.append(title, menu);
        openPopover(trigger, select, fragment, {
            minimumWidth: Math.max(176, trigger.getBoundingClientRect().width),
            role: 'dialog',
            focusTarget: selected || first,
        });
    }

    function enhanceSelect(select) {
        if (!(select instanceof HTMLSelectElement) || select.dataset.uiEnhanced) return;
        if (select.matches('.range-native, [hidden]')) return;
        if (select.multiple || Number(select.size) > 1) {
            enhanceMultiSelect(select);
            return;
        }
        if (!select.isConnected) return;

        const labels = associatedLabels(select);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-select';
        moveClasses(select, wrapper);
        wrapper.dataset.uiControl = 'select';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-select-trigger ui-control-trigger';
        trigger.id = select.id ? `${select.id}-trigger` : nextId('ui-select-trigger');
        trigger.setAttribute('aria-haspopup', 'listbox');
        trigger.setAttribute('aria-expanded', 'false');
        applyAccessibleName(trigger, select, '选择');

        const value = document.createElement('span');
        value.className = 'ui-control-value';
        trigger.append(value, icon('chevron-down'));

        select.dataset.uiEnhanced = 'select';
        select.tabIndex = -1;
        select.setAttribute('aria-hidden', 'true');
        select.before(wrapper);
        wrapper.append(select, trigger);
        bindAssociatedLabels(select, trigger, labels);
        trigger.addEventListener('click', () => openSelect(select, trigger));
        trigger.addEventListener('keydown', event => {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                openSelect(select, trigger);
            }
        });
        syncSelect(select);
    }

    function selectedOptions(select) {
        return Array.from(select.options).filter(option => option.selected && !option.disabled);
    }

    function syncMultiSelect(select) {
        const wrapper = select.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-multi-trigger');
        const value = wrapper.querySelector('.ui-control-value');
        if (!trigger || !value) return;
        const labels = selectedOptions(select)
            .map(option => option.textContent.trim())
            .filter(Boolean);
        value.textContent = labels.length > 2
            ? `${labels.slice(0, 2).join('、')} +${labels.length - 2}`
            : labels.join('、') || select.getAttribute('data-placeholder') || '请选择';
        value.classList.toggle('is-placeholder', labels.length === 0);
        trigger.disabled = select.disabled;
        wrapper.classList.toggle('is-disabled', select.disabled);
        trigger.setAttribute('aria-expanded', String(activeTrigger === trigger && !popover.hidden));
    }

    function emitMultiSelectChange(select) {
        select.dispatchEvent(new Event('input', { bubbles: true }));
        select.dispatchEvent(new Event('change', { bubbles: true }));
        syncMultiSelect(select);
    }

    function paintMultiOption(item, option) {
        const selected = Boolean(option.selected && !option.disabled);
        item.setAttribute('aria-selected', String(selected));
        const check = item.querySelector('.ui-multi-select-check');
        check.replaceChildren();
        if (selected) check.appendChild(icon('check'));
    }

    function buildMultiSelectMenu(select) {
        const menu = document.createElement('div');
        menu.className = 'ui-multi-select-list';
        menu.setAttribute('role', 'listbox');
        menu.setAttribute('aria-multiselectable', 'true');
        menu.setAttribute('aria-label', controlLabel(select, '多选项'));

        Array.from(select.options).forEach((option, index) => {
            const item = document.createElement('button');
            item.type = 'button';
            item.className = 'ui-multi-select-option';
            item.setAttribute('role', 'option');
            item.disabled = option.disabled;
            item.dataset.optionIndex = String(index);

            const check = document.createElement('span');
            check.className = 'ui-multi-select-check';
            check.setAttribute('aria-hidden', 'true');
            const label = document.createElement('span');
            label.className = 'ui-multi-select-label';
            label.textContent = option.textContent.trim();
            item.append(check, label);
            paintMultiOption(item, option);

            item.addEventListener('click', () => {
                option.selected = !option.selected;
                paintMultiOption(item, option);
                refreshIcons(menu);
                emitMultiSelectChange(select);
            });
            menu.appendChild(item);
        });

        menu.addEventListener('keydown', event => {
            const items = Array.from(menu.querySelectorAll('.ui-multi-select-option:not(:disabled)'));
            const current = items.indexOf(document.activeElement);
            if (event.key === 'ArrowDown') {
                event.preventDefault();
                items[Math.min(items.length - 1, current + 1)]?.focus();
            } else if (event.key === 'ArrowUp') {
                event.preventDefault();
                items[Math.max(0, current <= 0 ? 0 : current - 1)]?.focus();
            } else if (event.key === 'Home') {
                event.preventDefault();
                items[0]?.focus();
            } else if (event.key === 'End') {
                event.preventDefault();
                items[items.length - 1]?.focus();
            } else if (event.key === ' ' || event.key === 'Enter') {
                if (!document.activeElement?.matches('.ui-multi-select-option')) return;
                event.preventDefault();
                document.activeElement.click();
            } else if (event.key === 'Tab') {
                closePopover({ restoreFocus: true });
            }
        });
        return menu;
    }

    function openMultiSelect(select, trigger) {
        const menu = buildMultiSelectMenu(select);
        const first = menu.querySelector('.ui-multi-select-option:not(:disabled)');
        const selected = menu.querySelector('[aria-selected="true"]:not(:disabled)');
        const fragment = document.createDocumentFragment();
        const title = document.createElement('div');
        title.className = 'ui-popover-title';
        title.textContent = controlLabel(select, '选择');
        const footer = document.createElement('div');
        footer.className = 'ui-multi-select-footer';
        const clear = document.createElement('button');
        clear.type = 'button';
        clear.className = 'ui-calendar-action';
        clear.textContent = '清空';
        clear.addEventListener('click', () => {
            Array.from(select.options).forEach(option => {
                if (!option.disabled) option.selected = false;
            });
            menu.querySelectorAll('.ui-multi-select-option').forEach(item => {
                paintMultiOption(item, select.options[Number(item.dataset.optionIndex)]);
            });
            refreshIcons(menu);
            emitMultiSelectChange(select);
        });
        const done = document.createElement('button');
        done.type = 'button';
        done.className = 'ui-calendar-action';
        done.textContent = '完成';
        done.addEventListener('click', () => closePopover({ restoreFocus: true }));
        footer.append(clear, done);
        fragment.append(title, menu, footer);
        openPopover(trigger, select, fragment, {
            minimumWidth: Math.max(208, trigger.getBoundingClientRect().width),
            role: 'dialog',
            focusTarget: selected || first,
        });
        requestAnimationFrame(() => {
            if (popover.hidden || activeTrigger !== trigger) return;
            (menu.querySelector('[aria-selected="true"]:not(:disabled)') || first)
                ?.scrollIntoView({ block: 'nearest' });
        });
    }

    function enhanceMultiSelect(select) {
        if (!(select instanceof HTMLSelectElement) || select.dataset.uiEnhanced) return;
        if (!select.multiple || !select.classList.contains('input-field') || !select.isConnected) return;

        const labels = associatedLabels(select);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-multi-select';
        moveClasses(select, wrapper);
        wrapper.dataset.uiControl = 'multi-select';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-multi-trigger ui-control-trigger';
        trigger.id = select.id ? `${select.id}-trigger` : nextId('ui-multi-trigger');
        trigger.setAttribute('aria-haspopup', 'listbox');
        trigger.setAttribute('aria-expanded', 'false');
        applyAccessibleName(trigger, select, '多选');

        const value = document.createElement('span');
        value.className = 'ui-control-value';
        trigger.append(value, icon('chevron-down'));

        select.dataset.uiEnhanced = 'multiple';
        select.tabIndex = -1;
        select.setAttribute('aria-hidden', 'true');
        select.before(wrapper);
        wrapper.append(select, trigger);
        bindAssociatedLabels(select, trigger, labels);
        trigger.addEventListener('click', () => {
            if (activeTrigger === trigger && !popover.hidden) closePopover({ restoreFocus: true });
            else openMultiSelect(select, trigger);
        });
        trigger.addEventListener('keydown', event => {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                openMultiSelect(select, trigger);
            }
        });
        syncMultiSelect(select);
    }

    function normalizeColor(value) {
        return window.BabyTheme?.normalize(value) || '#00e5a0';
    }

    function syncColor(input) {
        const wrapper = input.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-color-trigger');
        const value = wrapper.querySelector('.ui-control-value');
        const preview = wrapper.querySelector('.ui-color-preview');
        if (!trigger || !value || !preview) return;
        const color = normalizeColor(input.value);
        value.textContent = color.toUpperCase();
        value.classList.remove('is-placeholder');
        preview.style.backgroundColor = color;
        trigger.disabled = input.disabled;
        wrapper.classList.toggle('is-disabled', input.disabled);
        trigger.setAttribute('aria-expanded', String(activeTrigger === trigger && !popover.hidden));
    }

    function openColor(input, trigger) {
        const palette = [
            '#00e5a0',
            '#2dd4bf',
            '#38bdf8',
            '#60a5fa',
            '#818cf8',
            '#a78bfa',
            '#f472b6',
            '#fb7185',
            '#fb923c',
            '#fbbf24',
            '#a3e635',
            '#94a3b8',
        ];
        const picker = document.createElement('div');
        picker.className = 'ui-color-picker';
        const title = document.createElement('div');
        title.className = 'ui-popover-title';
        title.textContent = '宝宝主题色';
        const grid = document.createElement('div');
        grid.className = 'ui-color-grid';
        grid.setAttribute('role', 'listbox');
        grid.setAttribute('aria-label', '主题色预设');

        const nativeCustom = document.createElement('input');
        nativeCustom.type = 'color';
        nativeCustom.className = 'ui-color-native';
        nativeCustom.setAttribute('aria-label', '自定义主题色');
        const hexInput = document.createElement('input');
        hexInput.type = 'text';
        hexInput.className = 'ui-color-hex';
        hexInput.maxLength = 7;
        hexInput.spellcheck = false;
        hexInput.setAttribute('aria-label', '主题色十六进制值');
        hexInput.inputMode = 'text';
        hexInput.autocomplete = 'off';
        const custom = document.createElement('label');
        custom.className = 'ui-color-custom';
        const customLabel = document.createElement('span');
        customLabel.className = 'ui-color-custom-label';
        customLabel.textContent = '自定义';
        custom.append(nativeCustom, hexInput, customLabel);

        function setPickerColor(value) {
            const color = normalizeColor(value);
            nativeCustom.value = color;
            hexInput.value = color.toUpperCase();
            grid.querySelectorAll('[data-color-value]').forEach(item => {
                item.setAttribute('aria-selected', String(normalizeColor(item.dataset.colorValue) === color));
            });
            return color;
        }

        function selectColor(value) {
            const color = setPickerColor(value);
            setNativeValue(input, color);
            syncColor(input);
        }

        palette.forEach(color => {
            const item = document.createElement('button');
            item.type = 'button';
            item.className = 'ui-color-swatch';
            item.dataset.colorValue = color;
            item.style.setProperty('--ui-swatch-color', color);
            item.setAttribute('role', 'option');
            item.setAttribute('aria-label', `选择主题色 ${color.toUpperCase()}`);
            item.setAttribute('title', color.toUpperCase());
            item.addEventListener('click', () => selectColor(color));
            grid.appendChild(item);
        });
        grid.addEventListener('keydown', event => {
            if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
            const items = Array.from(grid.querySelectorAll('.ui-color-swatch'));
            const current = items.indexOf(document.activeElement);
            if (current < 0) return;
            event.preventDefault();
            const offsets = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -6, ArrowDown: 6 };
            let next = current;
            if (event.key === 'Home') next = 0;
            else if (event.key === 'End') next = items.length - 1;
            else next = Math.max(0, Math.min(items.length - 1, current + offsets[event.key]));
            items[next]?.focus();
        });

        nativeCustom.addEventListener('input', () => selectColor(nativeCustom.value));
        hexInput.addEventListener('input', () => {
            const value = hexInput.value.trim();
            if (/^#[0-9a-f]{6}$/i.test(value)) {
                nativeCustom.value = value;
                setNativeValue(input, value.toLowerCase());
                syncColor(input);
                grid.querySelectorAll('[data-color-value]').forEach(item => {
                    item.setAttribute('aria-selected', String(item.dataset.colorValue === value.toLowerCase()));
                });
            }
        });
        hexInput.addEventListener('blur', () => {
            setPickerColor(input.value);
        });

        const footer = document.createElement('div');
        footer.className = 'ui-color-footer';
        const done = document.createElement('button');
        done.type = 'button';
        done.className = 'ui-calendar-action';
        done.textContent = '完成';
        done.addEventListener('click', () => closePopover({ restoreFocus: true }));
        footer.appendChild(done);

        setPickerColor(input.value);
        picker.append(title, grid, custom, footer);
        openPopover(trigger, input, picker, {
            minimumWidth: Math.max(268, trigger.getBoundingClientRect().width),
            role: 'dialog',
            focusTarget: grid.querySelector('[aria-selected="true"]') || grid.querySelector('button'),
        });
    }

    function enhanceColor(input) {
        if (!(input instanceof HTMLInputElement) || input.dataset.uiEnhanced) return;
        if (input.type !== 'color' || !input.classList.contains('input-field') || !input.isConnected) return;

        const labels = associatedLabels(input);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-color';
        moveClasses(input, wrapper);
        wrapper.dataset.uiControl = 'color';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-color-trigger ui-control-trigger';
        trigger.id = input.id ? `${input.id}-trigger` : nextId('ui-color-trigger');
        trigger.setAttribute('aria-haspopup', 'dialog');
        trigger.setAttribute('aria-expanded', 'false');
        applyAccessibleName(trigger, input, '选择主题色');

        const preview = document.createElement('span');
        preview.className = 'ui-color-preview';
        preview.setAttribute('aria-hidden', 'true');
        const value = document.createElement('span');
        value.className = 'ui-control-value';
        const action = document.createElement('span');
        action.className = 'ui-color-action';
        action.textContent = '选择';
        trigger.append(preview, value, action);

        input.dataset.uiEnhanced = 'color';
        input.tabIndex = -1;
        input.setAttribute('aria-hidden', 'true');
        input.before(wrapper);
        wrapper.append(input, trigger);
        bindAssociatedLabels(input, trigger, labels);
        trigger.addEventListener('click', () => {
            if (activeTrigger === trigger && !popover.hidden) closePopover({ restoreFocus: true });
            else openColor(input, trigger);
        });
        input.addEventListener('input', () => syncColor(input));
        input.addEventListener('change', () => syncColor(input));
        syncColor(input);
    }

    function pad(value) {
        return String(value).padStart(2, '0');
    }

    function parseDate(value) {
        const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value || '');
        if (!match) return null;
        return new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
    }

    function formatDateInput(date) {
        return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
    }

    function formatDateDisplay(value) {
        const date = parseDate(value);
        if (!date) return '';
        return new Intl.DateTimeFormat('zh-CN', {
            year: 'numeric',
            month: '2-digit',
            day: '2-digit',
        }).format(date);
    }

    function showLunarDates() {
        return window.AppPreferences?.showLunar === true;
    }

    function lunarDay(value) {
        const date = value instanceof Date ? value : parseDate(value);
        if (!date) return '';
        if (!lunarDayFormatter) {
            lunarDayFormatter = new Intl.DateTimeFormat('zh-CN-u-ca-chinese', {
                day: 'numeric',
            });
        }
        const dayPart = lunarDayFormatter.formatToParts(date).find(part => part.type === 'day');
        const day = Number(dayPart?.value);
        return lunarDayNames[day] || lunarDayFormatter.format(date).replace(/日$/, '');
    }

    function lunarDate(value) {
        const date = value instanceof Date ? value : parseDate(value);
        if (!date) return '';
        if (!lunarMonthFormatter) {
            lunarMonthFormatter = new Intl.DateTimeFormat('zh-CN-u-ca-chinese', {
                month: 'long',
            });
        }
        return `${lunarMonthFormatter.format(date)}${lunarDay(date)}`;
    }

    function syncDate(input) {
        const wrapper = input.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-date-trigger');
        const value = wrapper.querySelector('.ui-control-value');
        if (!trigger || !value) return;
        const display = formatDateDisplay(input.value);
        value.textContent = display || input.getAttribute('data-placeholder') || '选择日期';
        value.classList.toggle('is-placeholder', !display);
        trigger.disabled = input.disabled;
        wrapper.classList.toggle('is-disabled', input.disabled);
    }

    function dateAllowed(input, value) {
        if (input.min && value < input.min) return false;
        if (input.max && value > input.max) return false;
        return true;
    }

    function openDate(input, trigger) {
        closePopover();
        const selectedDate = parseDate(input.value);
        const initial = selectedDate || new Date();
        let viewYear = initial.getFullYear();
        let viewMonth = initial.getMonth();
        let quickMode = false;

        function selectDate(value) {
            if (!dateAllowed(input, value)) return;
            setNativeValue(input, value);
            syncDate(input);
            closePopover({ restoreFocus: true });
        }

        function createFooter() {
            const footer = document.createElement('div');
            footer.className = 'ui-calendar-footer';
            const lunarToggle = document.createElement('button');
            lunarToggle.type = 'button';
            lunarToggle.className = 'ui-calendar-lunar-toggle';
            lunarToggle.setAttribute('role', 'switch');
            lunarToggle.setAttribute('aria-checked', String(showLunarDates()));
            lunarToggle.setAttribute('aria-label', '在日期下方显示农历');
            const lunarLabel = document.createElement('span');
            lunarLabel.textContent = '农历';
            const lunarSwitch = document.createElement('span');
            lunarSwitch.className = 'ui-calendar-lunar-switch';
            lunarSwitch.setAttribute('aria-hidden', 'true');
            const lunarThumb = document.createElement('span');
            lunarThumb.className = 'ui-calendar-lunar-thumb';
            lunarSwitch.appendChild(lunarThumb);
            lunarToggle.append(lunarLabel, lunarSwitch);
            lunarToggle.addEventListener('click', async () => {
                if (lunarToggle.disabled) return;
                const next = !showLunarDates();
                lunarToggle.disabled = true;
                lunarToggle.setAttribute('aria-busy', 'true');
                try {
                    await window.AppPreferences?.setLunarPersisted(next);
                    if (popover.hidden || activeTrigger !== trigger) return;
                    render('lunar');
                } catch (error) {
                    lunarToggle.disabled = false;
                    lunarToggle.removeAttribute('aria-busy');
                    focusWithoutScroll(lunarToggle);
                    window.showToast?.(error.message || '保存农历设置失败', 'error');
                }
            });

            const actions = document.createElement('div');
            actions.className = 'ui-calendar-footer-actions';
            const todayButton = document.createElement('button');
            todayButton.type = 'button';
            todayButton.className = 'ui-calendar-action';
            todayButton.textContent = '今天';
            todayButton.addEventListener('click', () => selectDate(formatDateInput(new Date())));
            const clearButton = document.createElement('button');
            clearButton.type = 'button';
            clearButton.className = 'ui-calendar-action';
            clearButton.textContent = '清除';
            clearButton.addEventListener('click', () => {
                setNativeValue(input, '');
                syncDate(input);
                closePopover({ restoreFocus: true });
            });
            actions.append(todayButton, clearButton);
            footer.append(lunarToggle, actions);
            return footer;
        }

        function renderDate(focusTarget = 'selected') {
            const calendar = document.createElement('div');
            calendar.className = 'ui-calendar';

            const header = document.createElement('div');
            header.className = 'ui-calendar-header';
            const previous = document.createElement('button');
            previous.type = 'button';
            previous.className = 'ui-calendar-nav';
            previous.setAttribute('aria-label', '上个月');
            previous.append(icon('chevron-left'));
            const title = document.createElement('button');
            title.type = 'button';
            title.className = 'ui-calendar-title ui-calendar-title-button';
            title.setAttribute('aria-expanded', 'false');
            title.setAttribute('aria-label', `快速调整年月，当前 ${viewYear}年${viewMonth + 1}月`);
            const titleText = document.createElement('span');
            titleText.textContent = `${viewYear}年${viewMonth + 1}月`;
            title.append(titleText, icon('chevron-down'));
            const next = document.createElement('button');
            next.type = 'button';
            next.className = 'ui-calendar-nav';
            next.setAttribute('aria-label', '下个月');
            next.append(icon('chevron-right'));
            previous.addEventListener('click', () => {
                viewMonth -= 1;
                if (viewMonth < 0) {
                    viewMonth = 11;
                    viewYear -= 1;
                }
                renderDate('previous');
            });
            next.addEventListener('click', () => {
                viewMonth += 1;
                if (viewMonth > 11) {
                    viewMonth = 0;
                    viewYear += 1;
                }
                renderDate('next');
            });
            title.addEventListener('click', () => {
                quickMode = true;
                renderQuick('year');
            });
            header.append(previous, title, next);

            const weekdays = document.createElement('div');
            weekdays.className = 'ui-calendar-weekdays';
            ['一', '二', '三', '四', '五', '六', '日'].forEach(day => {
                const item = document.createElement('span');
                item.textContent = day;
                weekdays.appendChild(item);
            });

            const grid = document.createElement('div');
            grid.className = 'ui-calendar-grid';
            grid.setAttribute('role', 'group');
            grid.setAttribute('aria-label', `${viewYear}年${viewMonth + 1}月`);
            const firstDay = new Date(viewYear, viewMonth, 1);
            const offset = (firstDay.getDay() + 6) % 7;
            for (let i = 0; i < offset; i += 1) {
                const blank = document.createElement('span');
                blank.className = 'ui-calendar-blank';
                grid.appendChild(blank);
            }

            const days = new Date(viewYear, viewMonth + 1, 0).getDate();
            const today = formatDateInput(new Date());
            for (let day = 1; day <= days; day += 1) {
                const value = formatDateInput(new Date(viewYear, viewMonth, day));
                const button = document.createElement('button');
                button.type = 'button';
                button.className = 'ui-calendar-day';
                const dayNumber = document.createElement('span');
                dayNumber.className = 'ui-calendar-day-number';
                dayNumber.textContent = String(day);
                button.appendChild(dayNumber);
                if (showLunarDates()) {
                    const lunar = document.createElement('span');
                    lunar.className = 'ui-calendar-lunar';
                    lunar.textContent = lunarDay(value);
                    button.appendChild(lunar);
                }
                const fullLunar = showLunarDates() ? lunarDate(value) : '';
                button.setAttribute(
                    'aria-label',
                    `${formatDateDisplay(value)}${fullLunar ? `，农历${fullLunar}` : ''}`
                );
                button.setAttribute('aria-pressed', String(value === input.value));
                button.classList.toggle('is-today', value === today);
                button.classList.toggle('is-selected', value === input.value);
                button.disabled = !dateAllowed(input, value);
                button.addEventListener('click', () => selectDate(value));
                grid.appendChild(button);
            }
            while (grid.children.length < 42) {
                const blank = document.createElement('span');
                blank.className = 'ui-calendar-blank';
                blank.setAttribute('aria-hidden', 'true');
                grid.appendChild(blank);
            }

            calendar.append(header, weekdays, grid, createFooter());
            popover.replaceChildren(calendar);
            popover.setAttribute('role', 'dialog');
            popover.setAttribute('aria-label', '选择日期');
            refreshIcons(popover);
            positionPopover(trigger, activePlacement);
            requestAnimationFrame(() => {
                if (popover.hidden || activeTrigger !== trigger) return;
                const selected = popover.querySelector('.ui-calendar-day.is-selected:not(:disabled)');
                const current = popover.querySelector('.ui-calendar-day.is-today:not(:disabled)');
                const navigation = focusTarget === 'previous'
                    ? popover.querySelector('.ui-calendar-nav[aria-label="上个月"]')
                    : focusTarget === 'next'
                        ? popover.querySelector('.ui-calendar-nav[aria-label="下个月"]')
                        : focusTarget === 'title'
                            ? popover.querySelector('.ui-calendar-title-button')
                            : focusTarget === 'lunar'
                                ? popover.querySelector('.ui-calendar-lunar-toggle')
                                : null;
                focusWithoutScroll(
                    navigation
                    || selected
                    || current
                    || popover.querySelector('.ui-calendar-day:not(:disabled)')
                );
            });
        }

        function renderQuick(focusTarget = 'year') {
            const calendar = document.createElement('div');
            calendar.className = 'ui-calendar ui-calendar-quick';

            const header = document.createElement('div');
            header.className = 'ui-calendar-header';
            const back = document.createElement('button');
            back.type = 'button';
            back.className = 'ui-calendar-nav';
            back.setAttribute('aria-label', '返回日期选择');
            back.append(icon('chevron-left'));
            back.addEventListener('click', () => {
                quickMode = false;
                renderDate('title');
            });
            const title = document.createElement('div');
            title.className = 'ui-calendar-title';
            title.textContent = '调整年月';
            const spacer = document.createElement('span');
            spacer.className = 'ui-calendar-nav-spacer';
            spacer.setAttribute('aria-hidden', 'true');
            header.append(back, title, spacer);

            const body = document.createElement('div');
            body.className = 'ui-calendar-quick-body';

            const yearList = document.createElement('div');
            yearList.className = 'ui-calendar-year-list';
            yearList.setAttribute('role', 'listbox');
            yearList.setAttribute('aria-label', '年份');
            const currentYear = new Date().getFullYear();
            const firstYear = Math.min(1900, currentYear - 100);
            const lastYear = Math.max(2100, currentYear + 20);
            for (let year = firstYear; year <= lastYear; year += 1) {
                const yearButton = document.createElement('button');
                yearButton.type = 'button';
                yearButton.className = 'ui-calendar-year-option';
                yearButton.textContent = String(year);
                yearButton.dataset.calendarYear = String(year);
                yearButton.tabIndex = year === viewYear ? 0 : -1;
                yearButton.setAttribute('role', 'option');
                yearButton.setAttribute('aria-selected', String(year === viewYear));
                yearButton.classList.toggle('is-selected', year === viewYear);
                yearButton.addEventListener('click', () => {
                    viewYear = year;
                    renderQuick('year');
                });
                yearList.appendChild(yearButton);
            }
            yearList.addEventListener('keydown', event => {
                if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
                event.preventDefault();
                const options = [...yearList.querySelectorAll('[data-calendar-year]')];
                const current = options.indexOf(document.activeElement);
                let next = current;
                if (event.key === 'Home') next = 0;
                if (event.key === 'End') next = options.length - 1;
                if (event.key === 'ArrowDown') next = Math.min(options.length - 1, current + 1);
                if (event.key === 'ArrowUp') next = Math.max(0, current - 1);
                focusWithoutScroll(options[next]);
            });
            yearList.addEventListener('focusin', event => {
                const focused = event.target.closest('[data-calendar-year]');
                if (!focused) return;
                yearList.querySelectorAll('[data-calendar-year]').forEach(option => {
                    option.tabIndex = option === focused ? 0 : -1;
                });
            });

            const monthGrid = document.createElement('div');
            monthGrid.className = 'ui-calendar-month-grid';
            monthGrid.setAttribute('role', 'group');
            monthGrid.setAttribute('aria-label', '月份');
            for (let month = 0; month < 12; month += 1) {
                const monthButton = document.createElement('button');
                monthButton.type = 'button';
                monthButton.className = 'ui-calendar-month-option';
                monthButton.textContent = `${month + 1}月`;
                monthButton.dataset.calendarMonth = String(month);
                monthButton.tabIndex = month === viewMonth ? 0 : -1;
                monthButton.setAttribute('aria-pressed', String(month === viewMonth));
                monthButton.classList.toggle('is-selected', month === viewMonth);
                monthButton.addEventListener('click', () => {
                    viewMonth = month;
                    quickMode = false;
                    renderDate('selected');
                });
                monthGrid.appendChild(monthButton);
            }
            monthGrid.addEventListener('keydown', event => {
                if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) {
                    return;
                }
                event.preventDefault();
                const options = [...monthGrid.querySelectorAll('[data-calendar-month]')];
                const current = options.indexOf(document.activeElement);
                const offsets = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -3, ArrowDown: 3 };
                let next = current;
                if (event.key === 'Home') next = 0;
                if (event.key === 'End') next = options.length - 1;
                if (event.key in offsets) next = Math.min(options.length - 1, Math.max(0, current + offsets[event.key]));
                focusWithoutScroll(options[next]);
            });
            monthGrid.addEventListener('focusin', event => {
                const focused = event.target.closest('[data-calendar-month]');
                if (!focused) return;
                monthGrid.querySelectorAll('[data-calendar-month]').forEach(option => {
                    option.tabIndex = option === focused ? 0 : -1;
                });
            });

            body.append(yearList, monthGrid);
            calendar.append(header, body, createFooter());
            popover.replaceChildren(calendar);
            popover.setAttribute('role', 'dialog');
            popover.setAttribute('aria-label', '快速调整年月');
            refreshIcons(popover);
            positionPopover(trigger, activePlacement);
            requestAnimationFrame(() => {
                if (popover.hidden || activeTrigger !== trigger) return;
                const selectedYear = popover.querySelector('.ui-calendar-year-option.is-selected');
                if (selectedYear) {
                    yearList.scrollTop = Math.max(
                        0,
                        selectedYear.offsetTop - (yearList.clientHeight - selectedYear.offsetHeight) / 2
                    );
                }
                const selectedMonth = popover.querySelector('.ui-calendar-month-option.is-selected');
                const target = focusTarget === 'back'
                    ? back
                    : focusTarget === 'month'
                        ? selectedMonth
                        : focusTarget === 'lunar'
                            ? popover.querySelector('.ui-calendar-lunar-toggle')
                            : selectedYear || selectedMonth;
                focusWithoutScroll(target);
            });
        }

        function render(focusTarget = 'selected') {
            if (quickMode) renderQuick(focusTarget);
            else renderDate(focusTarget);
        }

        popover.replaceChildren();
        popover.hidden = false;
        popover.setAttribute('role', 'dialog');
        popover.setAttribute('aria-label', '选择日期');
        activeTrigger = trigger;
        activeControl = input;
        activePlacement = { width: datePickerWidth };
        trigger.setAttribute('aria-expanded', 'true');
        trigger.classList.add('is-open');
        render();
        if (popover.hidden) return;
    }

    function enhanceDate(input) {
        if (!(input instanceof HTMLInputElement) || input.dataset.uiEnhanced) return;
        if (input.type !== 'date' || !input.classList.contains('input-field') || !input.isConnected) return;

        const labels = associatedLabels(input);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-date';
        moveClasses(input, wrapper);
        wrapper.dataset.uiControl = 'date';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-date-trigger ui-control-trigger';
        trigger.id = input.id ? `${input.id}-trigger` : nextId('ui-date-trigger');
        trigger.setAttribute('aria-haspopup', 'dialog');
        trigger.setAttribute('aria-expanded', 'false');
        applyAccessibleName(trigger, input, '选择日期');

        const value = document.createElement('span');
        value.className = 'ui-control-value';
        trigger.append(value, icon('calendar-days'));

        input.dataset.uiEnhanced = 'date';
        input.tabIndex = -1;
        input.setAttribute('aria-hidden', 'true');
        input.before(wrapper);
        wrapper.append(input, trigger);
        bindAssociatedLabels(input, trigger, labels);
        trigger.addEventListener('click', () => {
            if (activeTrigger === trigger && !popover.hidden) closePopover({ restoreFocus: true });
            else openDate(input, trigger);
        });
        syncDate(input);
    }

    function syncTime(input) {
        const wrapper = input.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-time-trigger');
        const value = wrapper.querySelector('.ui-control-value');
        if (!trigger || !value) return;
        value.textContent = input.value || input.getAttribute('data-placeholder') || '选择时间';
        value.classList.toggle('is-placeholder', !input.value);
        trigger.disabled = input.disabled;
        wrapper.classList.toggle('is-disabled', input.disabled);
    }

    // Three identical cycles keep the wheel seamless; only the middle cycle is exposed to assistive tech.
    function createTimeWheel(values, initialValue, label, key, onValueChange) {
        const copyCount = 3;
        const middleCopy = 1;
        const valueCount = values.length;
        const totalOptions = valueCount * copyCount;
        const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
        const wheel = document.createElement('div');
        wheel.className = 'ui-time-wheel';
        const list = document.createElement('div');
        list.className = 'ui-time-list';
        list.setAttribute('role', 'listbox');
        list.setAttribute('aria-label', label);
        list.setAttribute('aria-orientation', 'vertical');
        list.tabIndex = 0;

        const buttons = [];
        let value = Math.max(0, Math.min(valueCount - 1, Number(initialValue) || 0));
        let activeIndex = valueCount + value;
        let scrollFrame = 0;
        let settleTimer = 0;
        let destroyed = false;

        function optionStep() {
            return buttons[0]?.offsetHeight || 40;
        }

        function cycleHeight() {
            return optionStep() * valueCount;
        }

        function paint(nextValue) {
            value = nextValue;
            buttons.forEach((button, index) => {
                const selected = Number(button.dataset.value) === value;
                button.classList.toggle('is-selected', selected);
                if (index >= valueCount && index < valueCount * 2) {
                    button.setAttribute('aria-selected', String(selected));
                }
            });
            const accessibleOption = buttons[valueCount + value];
            if (accessibleOption) {
                list.setAttribute('aria-activedescendant', accessibleOption.id);
                onValueChange(value);
            }
        }

        function applyIndex(nextIndex) {
            activeIndex = Math.max(0, Math.min(totalOptions - 1, nextIndex));
            paint(values[activeIndex % valueCount]);
        }

        function scrollToIndex(nextIndex, behavior) {
            const clamped = Math.max(0, Math.min(totalOptions - 1, nextIndex));
            list.scrollTo({
                top: clamped * optionStep(),
                behavior: behavior === 'smooth' && !reducedMotion.matches ? 'smooth' : 'auto',
            });
        }

        function centerActive(smooth) {
            scrollToIndex(activeIndex, smooth ? 'smooth' : 'auto');
        }

        function normalizeToMiddleCycle() {
            const height = cycleHeight();
            if (!height) return false;
            if (list.scrollTop < height) {
                list.scrollTop += height;
                return true;
            }
            if (list.scrollTop >= height * 2) {
                list.scrollTop -= height;
                return true;
            }
            return false;
        }

        function selectIndex(nextIndex, smooth) {
            applyIndex(nextIndex);
            scrollToIndex(nextIndex, smooth ? 'smooth' : 'auto');
            focusWithoutScroll(list);
        }

        function stepSelection(delta) {
            const nextIndex = activeIndex + delta;
            selectIndex(nextIndex, true);
        }

        function handleScroll() {
            if (scrollFrame) return;
            scrollFrame = requestAnimationFrame(() => {
                scrollFrame = 0;
                if (destroyed) return;
                const nextIndex = Math.round(list.scrollTop / optionStep());
                applyIndex(nextIndex);
                window.clearTimeout(settleTimer);
                settleTimer = window.setTimeout(() => {
                    if (destroyed) return;
                    normalizeToMiddleCycle();
                    const settledIndex = Math.round(list.scrollTop / optionStep());
                    applyIndex(settledIndex);
                    if (Math.abs(list.scrollTop - settledIndex * optionStep()) > 0.5) {
                        scrollToIndex(settledIndex, 'smooth');
                    }
                }, 120);
            });
        }

        for (let copy = 0; copy < copyCount; copy += 1) {
            values.forEach((optionValue, valueIndex) => {
                const index = copy * valueCount + valueIndex;
                const button = document.createElement('button');
                button.type = 'button';
                button.className = 'ui-time-option';
                button.dataset.value = String(optionValue);
                button.setAttribute('role', 'option');
                button.setAttribute('aria-label', `${label} ${pad(optionValue)}`);
                button.tabIndex = -1;
                if (copy !== middleCopy) {
                    button.setAttribute('aria-hidden', 'true');
                } else {
                    button.id = nextId(`ui-time-${key}-option`);
                    button.setAttribute('aria-posinset', String(valueIndex + 1));
                    button.setAttribute('aria-setsize', String(valueCount));
                }
                button.textContent = pad(optionValue);
                button.addEventListener('click', () => {
                    selectIndex(index, true);
                });
                buttons.push(button);
                list.appendChild(button);
            });
        }

        list.addEventListener('scroll', handleScroll, { passive: true });
        list.addEventListener('keydown', event => {
            if (event.key === 'ArrowUp') {
                event.preventDefault();
                stepSelection(-1);
            } else if (event.key === 'ArrowDown') {
                event.preventDefault();
                stepSelection(1);
            } else if (event.key === 'PageUp') {
                event.preventDefault();
                stepSelection(-5);
            } else if (event.key === 'PageDown') {
                event.preventDefault();
                stepSelection(5);
            } else if (event.key === 'Home') {
                event.preventDefault();
                selectIndex(valueCount, true);
            } else if (event.key === 'End') {
                event.preventDefault();
                selectIndex(valueCount * 2 - 1, true);
            }
        });

        paint(value);
        wheel.appendChild(list);

        return {
            element: wheel,
            focusTarget: list,
            getValue: () => value,
            center: () => centerActive(false),
            destroy() {
                destroyed = true;
                window.clearTimeout(settleTimer);
                if (scrollFrame) cancelAnimationFrame(scrollFrame);
            },
        };
    }

    function openTime(input, trigger) {
        const match = /^(\d{2}):(\d{2})/.exec(input.value || '');
        let hour = match ? Number(match[1]) : new Date().getHours();
        let minute = match ? Number(match[2]) : new Date().getMinutes();

        const picker = document.createElement('div');
        picker.className = 'ui-time-picker';
        const title = document.createElement('div');
        title.className = 'ui-time-title';
        title.textContent = '选择时间';
        const columns = document.createElement('div');
        columns.className = 'ui-time-columns';
        const hours = Array.from({ length: 24 }, (_, value) => value);
        const minutes = Array.from({ length: 60 }, (_, value) => value);
        const hourWheel = createTimeWheel(hours, hour, '小时', 'hour', value => {
            hour = value;
        });
        const minuteWheel = createTimeWheel(minutes, minute, '分钟', 'minute', value => {
            minute = value;
        });
        columns.append(hourWheel.element, minuteWheel.element);

        const footer = document.createElement('div');
        footer.className = 'ui-time-footer';
        const cancel = document.createElement('button');
        cancel.type = 'button';
        cancel.className = 'ui-calendar-action';
        cancel.textContent = '取消';
        cancel.addEventListener('click', () => closePopover({ restoreFocus: true }));
        const confirm = document.createElement('button');
        confirm.type = 'button';
        confirm.className = 'ui-calendar-action';
        confirm.textContent = '确定';
        confirm.addEventListener('click', () => {
            setNativeValue(input, `${pad(hourWheel.getValue())}:${pad(minuteWheel.getValue())}`);
            syncTime(input);
            closePopover({ restoreFocus: true });
        });
        footer.append(cancel, confirm);
        picker.append(title, columns, footer);

        openPopover(trigger, input, picker, {
            minimumWidth: 276,
            role: 'dialog',
            focusTarget: hourWheel.focusTarget,
            onClose() {
                hourWheel.destroy();
                minuteWheel.destroy();
            },
        });
        requestAnimationFrame(() => {
            hourWheel.center();
            minuteWheel.center();
        });
    }

    function enhanceTime(input) {
        if (!(input instanceof HTMLInputElement) || input.dataset.uiEnhanced) return;
        if (input.type !== 'time' || !input.classList.contains('input-field') || !input.isConnected) return;

        const labels = associatedLabels(input);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-time';
        moveClasses(input, wrapper);
        wrapper.dataset.uiControl = 'time';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-time-trigger ui-control-trigger';
        trigger.id = input.id ? `${input.id}-trigger` : nextId('ui-time-trigger');
        trigger.setAttribute('aria-haspopup', 'dialog');
        trigger.setAttribute('aria-expanded', 'false');
        applyAccessibleName(trigger, input, '选择时间');

        const value = document.createElement('span');
        value.className = 'ui-control-value';
        trigger.append(value, icon('clock-3'));

        input.dataset.uiEnhanced = 'time';
        input.tabIndex = -1;
        input.setAttribute('aria-hidden', 'true');
        input.before(wrapper);
        wrapper.append(input, trigger);
        bindAssociatedLabels(input, trigger, labels);
        trigger.addEventListener('click', () => {
            if (activeTrigger === trigger && !popover.hidden) closePopover({ restoreFocus: true });
            else openTime(input, trigger);
        });
        syncTime(input);
    }

    function syncFile(input) {
        const wrapper = input.closest('.ui-control');
        if (!wrapper) return;
        const trigger = wrapper.querySelector('.ui-file-trigger');
        const value = wrapper.querySelector('.ui-file-name');
        if (!trigger || !value) return;
        const file = input.files && input.files[0];
        value.textContent = file ? file.name : input.getAttribute('data-placeholder') || '选择文件';
        value.classList.toggle('is-placeholder', !file);
        trigger.disabled = input.disabled;
        wrapper.classList.toggle('is-disabled', input.disabled);
    }

    function enhanceFile(input) {
        if (!(input instanceof HTMLInputElement) || input.dataset.uiEnhanced) return;
        if (input.type !== 'file' || !input.classList.contains('input-field') || !input.isConnected) return;

        const labels = associatedLabels(input);
        const wrapper = document.createElement('div');
        wrapper.className = 'ui-control ui-file';
        moveClasses(input, wrapper);
        wrapper.dataset.uiControl = 'file';

        const trigger = document.createElement('button');
        trigger.type = 'button';
        trigger.className = 'ui-file-trigger ui-control-trigger';
        trigger.id = input.id ? `${input.id}-trigger` : nextId('ui-file-trigger');
        applyAccessibleName(trigger, input, '选择文件');

        const value = document.createElement('span');
        value.className = 'ui-file-name';
        const action = document.createElement('span');
        action.className = 'ui-file-action';
        action.textContent = '浏览';
        trigger.append(value, action);

        input.dataset.uiEnhanced = 'file';
        input.tabIndex = -1;
        input.setAttribute('aria-hidden', 'true');
        input.before(wrapper);
        wrapper.append(input, trigger);
        bindAssociatedLabels(input, trigger, labels);
        trigger.addEventListener('click', () => input.click());
        input.addEventListener('change', () => syncFile(input));
        syncFile(input);
    }

    function enhanceTree(root) {
        if (!root || !root.querySelectorAll) return;
        if (root.matches?.('select:not([data-ui-enhanced])')) enhanceSelect(root);
        if (root.matches?.('input[type="date"].input-field:not([data-ui-enhanced])')) enhanceDate(root);
        if (root.matches?.('input[type="time"].input-field:not([data-ui-enhanced])')) enhanceTime(root);
        if (root.matches?.('input[type="file"].input-field:not([data-ui-enhanced])')) enhanceFile(root);
        if (root.matches?.('input[type="color"].input-field:not([data-ui-enhanced])')) enhanceColor(root);
        root.querySelectorAll('select:not([data-ui-enhanced])').forEach(enhanceSelect);
        root.querySelectorAll('input[type="date"].input-field:not([data-ui-enhanced])').forEach(enhanceDate);
        root.querySelectorAll('input[type="time"].input-field:not([data-ui-enhanced])').forEach(enhanceTime);
        root.querySelectorAll('input[type="file"].input-field:not([data-ui-enhanced])').forEach(enhanceFile);
        root.querySelectorAll('input[type="color"].input-field:not([data-ui-enhanced])').forEach(enhanceColor);
    }

    const observer = new MutationObserver(records => {
        for (const record of records) {
            if (record.type === 'childList') {
                record.addedNodes.forEach(node => {
                    if (node.nodeType === Node.ELEMENT_NODE) enhanceTree(node);
                    if (node.nodeType === Node.ELEMENT_NODE && node.matches?.('select[data-ui-enhanced="select"]')) queueRefresh(node);
                });
                const select = record.target.closest?.('select[data-ui-enhanced="select"], select[data-ui-enhanced="multiple"]');
                if (select) queueRefresh(select);
            } else if (record.type === 'attributes') {
                const control = record.target;
                if (control.matches?.('select, input[type="date"], input[type="time"], input[type="file"], input[type="color"]')) {
                    queueRefresh(control);
                }
            }
        }
    });

    document.addEventListener('pointerdown', event => {
        if (popover.hidden) return;
        if (popover.contains(event.target) || (activeTrigger && activeTrigger.contains(event.target))) return;
        closePopover();
    }, true);

    document.addEventListener('keydown', event => {
        if (event.key === 'Escape' && !popover.hidden) {
            event.preventDefault();
            closePopover({ restoreFocus: true });
        }
    });

    window.addEventListener('resize', schedulePopoverReposition);
    window.addEventListener('scroll', event => {
        if (popover.contains(event.target)) return;
        schedulePopoverReposition();
    }, true);
    document.addEventListener('reset', event => {
        const form = event.target;
        if (!(form instanceof HTMLFormElement)) return;
        requestAnimationFrame(() => {
            form.querySelectorAll('[data-ui-enhanced]').forEach(queueRefresh);
        });
    });

    function init() {
        enhanceTree(document);
        observer.observe(document.body, {
            childList: true,
            subtree: true,
            attributes: true,
            attributeFilter: ['disabled', 'value', 'selected'],
        });
        refreshIcons();
    }

    window.ThemeControls = {
        close: closePopover,
        refresh: queueRefresh,
        setValue: setNativeValue,
        enhance: enhanceTree,
        lunarDay,
        lunarDate,
    };

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', init, { once: true });
    } else {
        init();
    }
})();
