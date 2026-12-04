(function () {
    'use strict';

    const DEFAULT_COLOR = '#00e5a0';
    const DARK_BASE = '#0a0f1a';
    const LIGHT_BASE = '#f1f5f9';
    const DARK_SURFACE = '#111827';
    const LIGHT_SURFACE = '#ffffff';
    const DARK_FOREGROUND = '#081018';
    const LIGHT_FOREGROUND = '#ffffff';
    let currentColor = DEFAULT_COLOR;

    function normalize(value) {
        const color = String(value || '').trim();
        return /^#[0-9a-f]{6}$/i.test(color) ? color.toLowerCase() : DEFAULT_COLOR;
    }

    function rgb(color) {
        const value = normalize(color);
        return [
            parseInt(value.slice(1, 3), 16),
            parseInt(value.slice(3, 5), 16),
            parseInt(value.slice(5, 7), 16),
        ];
    }

    function hex(channels) {
        return `#${channels
            .map(channel => Math.round(Math.max(0, Math.min(255, channel))).toString(16).padStart(2, '0'))
            .join('')}`;
    }

    function mix(from, to, amount) {
        const source = rgb(from);
        const target = rgb(to);
        const ratio = Math.max(0, Math.min(1, amount));
        return hex(source.map((channel, index) => channel + (target[index] - channel) * ratio));
    }

    function luminance(color) {
        const channels = rgb(color).map(channel => {
            const value = channel / 255;
            return value <= 0.04045
                ? value / 12.92
                : ((value + 0.055) / 1.055) ** 2.4;
        });
        return channels[0] * 0.2126 + channels[1] * 0.7152 + channels[2] * 0.0722;
    }

    function contrast(first, second) {
        const light = Math.max(luminance(first), luminance(second));
        const dark = Math.min(luminance(first), luminance(second));
        return (light + 0.05) / (dark + 0.05);
    }

    function ensureContrast(color, background, minimum = 4.5) {
        if (contrast(color, background) >= minimum) return normalize(color);
        const whiteRatio = contrast('#ffffff', background);
        const blackRatio = contrast('#000000', background);
        const target = whiteRatio >= blackRatio ? '#ffffff' : '#000000';
        let low = 0;
        let high = 1;
        for (let index = 0; index < 18; index += 1) {
            const middle = (low + high) / 2;
            if (contrast(mix(color, target, middle), background) >= minimum) high = middle;
            else low = middle;
        }
        return mix(color, target, high);
    }

    function foreground(color) {
        return contrast(LIGHT_FOREGROUND, color) >= contrast(DARK_FOREGROUND, color)
            ? LIGHT_FOREGROUND
            : DARK_FOREGROUND;
    }

    function apply(value, { announce = true } = {}) {
        const raw = normalize(value);
        const light = document.documentElement.getAttribute('data-theme') === 'light';
        const base = light ? LIGHT_BASE : DARK_BASE;
        const surface = light ? LIGHT_SURFACE : DARK_SURFACE;
        const accent = ensureContrast(
            ensureContrast(raw, base),
            surface
        );
        const dim = mix(accent, light ? '#000000' : '#ffffff', 0.14);
        const accentForeground = foreground(accent);
        const root = document.documentElement;

        currentColor = raw;
        root.style.setProperty('--c-baby-color', raw);
        root.style.setProperty('--c-accent', accent);
        root.style.setProperty('--c-accent-dim', dim);
        root.style.setProperty('--c-accent-foreground', accentForeground);
        if (root.dataset.babyColor !== raw) root.dataset.babyColor = raw;

        if (announce) {
            document.dispatchEvent(new CustomEvent('baby-tracker:baby-theme-changed', {
                detail: {
                    color: raw,
                    accent,
                    foreground: accentForeground,
                    light,
                },
            }));
        }
        return { color: raw, accent, foreground: accentForeground, light };
    }

    function refresh() {
        return apply(currentColor);
    }

    currentColor = normalize(document.documentElement.dataset.babyColor);
    apply(currentColor, { announce: false });

    const observer = new MutationObserver(records => {
        if (records.some(record => record.attributeName === 'data-theme')) refresh();
    });
    observer.observe(document.documentElement, {
        attributes: true,
        attributeFilter: ['data-theme'],
    });

    window.BabyTheme = {
        defaultColor: DEFAULT_COLOR,
        normalize,
        apply,
        refresh,
        ensureContrast,
        foreground,
        contrast,
        mix,
        current() {
            return currentColor;
        },
    };
})();
