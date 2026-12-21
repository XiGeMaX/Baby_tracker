// ── Dashboard (总览) ────────────────────────────────────────
const RECENT_RECORDS_BATCH_SIZE = 10;
const RECENT_RECORDS_MAX = 50;
const RECENT_RECORDS_SWIPE_THRESHOLD = 24;
const RECENT_RECORDS_ARM_DELAY = 240;

let dashboardData = null;
const recentRecordsState = {
    babyId: 0,
    records: [],
    total: 0,
    loading: false,
    exhausted: false,
    error: '',
};
let recentRecordsRequestId = 0;
let recentRecordsScrollBound = false;
let recentRecordsTouchBound = false;
let recentRecordsGestureTriggered = false;
let recentRecordsGestureTimer = null;
let recentRecordsArmTimer = null;
let recentRecordsLoadArmed = false;
let recentRecordsTouchStartY = null;
let recentRecordsTouchMovedUp = false;
let recentRecordsLastScrollY = window.scrollY;

async function initDashboard() {
    const dateEl = document.getElementById('today-date');
    if (dateEl) {
        dateEl.textContent = new Date().toLocaleDateString('zh-CN', {
            year: 'numeric', month: '2-digit', day: '2-digit', weekday: 'short'
        });
    }
    initRecentRecords();
    await refreshDashboard({ resetRecentRecords: true });
}

document.addEventListener('DOMContentLoaded', () => {
    initDashboard();
    document.addEventListener('visibilitychange', () => {
        if (!document.hidden && document.getElementById('recent-records')) {
            refreshDashboard({ resetRecentRecords: true });
        }
    });
});

document.addEventListener('baby-tracker:baby-changed', () => {
    if (document.getElementById('trends-page') || document.getElementById('growth-page') || document.getElementById('admin-settings-card')) {
        return;
    }
    if (document.getElementById('quick-buttons') || document.getElementById('recent-records')) {
        refreshDashboard({ resetRecentRecords: true });
    }
});

// 手动刷新（带旋转动画）
async function refreshDashboard({ resetRecentRecords = false } = {}) {
    try {
        const data = await api(`/api/records/today?date=${getLocalDate()}`);
        dashboardData = data;
        renderDashboard(data);
        if (resetRecentRecords) {
            await resetRecentRecordsList();
        } else {
            await refreshRecentRecords({ preserveCount: true });
        }
    } catch (e) {
        console.error('刷新失败:', e);
    }
}

function renderDashboard(data) {
    // 奶量进度环
    document.getElementById('milk-consumed').textContent = data.total_feed_ml;
    document.getElementById('milk-target').textContent = data.target_ml;
    document.getElementById('milk-remaining').textContent = data.remaining_ml;

    const ring = document.getElementById('milk-ring');
    if (ring) setProgressRing(ring, data.feed_progress);

    if (data.estimate) {
        document.getElementById('estimate-detail').textContent = data.estimate.calculation_detail;
    }

    // 喂养次数
    document.getElementById('feed-count').textContent = data.feed_count;
    document.getElementById('feed-total').textContent = data.estimated_feeds_per_day;
    document.getElementById('feed-progress-bar').style.width = (data.feed_progress * 100) + '%';
    document.getElementById('feeds-left').textContent = data.estimated_feeds_left;

    // 排泄
    document.getElementById('urine-count').textContent = data.urine_count;
    document.getElementById('stool-count').textContent = data.stool_count;

    // 上次喂养
    const lastFeedTime = document.getElementById('last-feed-time');
    if (!data.last_feed_time) {
        lastFeedTime.textContent = '暂无记录';
    } else {
        const lastFeedDate = data.last_feed_time.slice(0, 10);
        lastFeedTime.textContent = lastFeedDate === getLocalDate()
            ? formatTime(data.last_feed_time)
            : formatDateTime(data.last_feed_time);
    }

    // 快速记录按钮（仅首次渲染）
    const btnContainer = document.getElementById('quick-buttons');
    if (btnContainer && data.quick_buttons) {
        renderQuickButtons(data.quick_buttons);
    }

}

function renderQuickButtons(buttons) {
    const container = document.getElementById('quick-buttons');
    if (!container) return;

    const signature = JSON.stringify(buttons.map(btn => [btn.id, btn.type, btn.label]));
    if (container.dataset.buttonsSignature === signature) return;
    container.dataset.buttonsSignature = signature;

    const typeIcons = { feed: 'droplets', excrete: 'circle-dot', symptom: 'heart-pulse', supplement: 'pill' };
    const typeColors = { feed: 'text-blue-400', excrete: 'text-amber-400', symptom: 'text-red-400', supplement: 'text-emerald-400' };
    const typeBorders = { feed: 'border-blue-500/20', excrete: 'border-amber-500/20', symptom: 'border-red-500/20', supplement: 'border-emerald-500/20' };

    let html = '';
    for (const btn of buttons) {
        html += `
        <button type="button" class="quick-btn flex flex-col items-center gap-1 p-3 border ${typeBorders[btn.type]} bg-surface cursor-pointer"
                data-btn-id="${btn.id}" data-btn-label="${esc(btn.label)}">
            <i data-lucide="${typeIcons[btn.type]}" class="w-5 h-5 ${typeColors[btn.type]}"></i>
            <span class="text-xs text-text-secondary">${esc(btn.label)}</span>
        </button>`;
    }
    container.innerHTML = html;

    // 事件委托只绑定一次
    if (!container.dataset.delegateBound) {
        container.addEventListener('click', e => {
            const btn = e.target.closest('.quick-btn');
            if (!btn) return;
            e.preventDefault();
            const btnId = parseInt(btn.dataset.btnId);
            const label = btn.dataset.btnLabel;
            quickRecord(btnId, label, window.scrollY);
        });
        container.dataset.delegateBound = 'true';
    }

    lucide.createIcons();
}

async function quickRecord(btnId, label, scrollY = window.scrollY) {
    try {
        const now = new Date();
        const timestamp = `${now.getFullYear()}-${String(now.getMonth()+1).padStart(2,'0')}-${String(now.getDate()).padStart(2,'0')} ${String(now.getHours()).padStart(2,'0')}:${String(now.getMinutes()).padStart(2,'0')}:${String(now.getSeconds()).padStart(2,'0')}`;
        const data = await api(`/api/quick-record/${btnId}`, { method: 'POST', body: JSON.stringify({ timestamp, date: getLocalDate() }) });
        showToast(`${label} - 记录成功${syncToastSuffix(data)}`);
        // API 直接返回更新后的概览数据，无需二次请求
        dashboardData = data;
        renderDashboard(data);
        await refreshRecentRecords({ preserveCount: true });
        requestAnimationFrame(() => {
            if (Number.isFinite(scrollY) && window.scrollY !== scrollY) {
                window.scrollTo(0, scrollY);
            }
        });
    } catch (e) {
        showToast(e.message);
    }
}

function initRecentRecords() {
    const sentinel = document.getElementById('recent-records-load-more');
    if (!sentinel) return;

    if (!sentinel.dataset.bound) {
        sentinel.addEventListener('click', () => {
            loadMoreRecentRecords();
        });
        sentinel.dataset.bound = 'true';
    }

    if (!recentRecordsScrollBound) {
        window.addEventListener('scroll', handleRecentRecordsScroll, { passive: true });
        recentRecordsScrollBound = true;
    }
    if (!recentRecordsTouchBound) {
        window.addEventListener('touchstart', handleRecentRecordsTouchStart, { passive: true });
        window.addEventListener('touchmove', handleRecentRecordsTouchMove, { passive: true });
        window.addEventListener('touchend', handleRecentRecordsTouchEnd, { passive: true });
        window.addEventListener('touchcancel', handleRecentRecordsTouchCancel, { passive: true });
        window.addEventListener('wheel', handleRecentRecordsWheel, { passive: true });
        recentRecordsTouchBound = true;
    }
    recentRecordsLastScrollY = window.scrollY;
    recentRecordsGestureTriggered = false;
    recentRecordsLoadArmed = false;
    recentRecordsTouchStartY = null;
    recentRecordsTouchMovedUp = false;
}

function handleRecentRecordsScroll() {
    const scrollY = window.scrollY;
    const scrollingDown = scrollY > recentRecordsLastScrollY + 1;
    recentRecordsLastScrollY = scrollY;

    scheduleRecentRecordsGestureRelease(180);

    if (recentRecordsState.loading || recentRecordsState.exhausted) {
        return;
    }
    if (!recentRecordsLoaderNearViewport()) {
        disarmRecentRecordsLoader();
        return;
    }
    if (scrollingDown && recentRecordsTouchStartY === null) {
        scheduleRecentRecordsArm();
    }
}

function handleRecentRecordsTouchStart(event) {
    if (event.touches.length !== 1) return;
    recentRecordsTouchStartY = event.touches[0].clientY;
    recentRecordsTouchMovedUp = false;
    recentRecordsGestureTriggered = false;
}

function handleRecentRecordsTouchMove(event) {
    if (recentRecordsTouchStartY === null || event.touches.length !== 1) return;
    const distance = recentRecordsTouchStartY - event.touches[0].clientY;
    if (distance < RECENT_RECORDS_SWIPE_THRESHOLD) return;

    recentRecordsTouchMovedUp = true;
    if (!recentRecordsLoadArmed || recentRecordsGestureTriggered ||
        recentRecordsState.loading || recentRecordsState.exhausted ||
        !recentRecordsLoaderNearViewport()) {
        return;
    }

    recentRecordsGestureTriggered = true;
    loadMoreRecentRecords();
}

function handleRecentRecordsTouchEnd() {
    const movedUp = recentRecordsTouchMovedUp;
    recentRecordsTouchStartY = null;
    recentRecordsTouchMovedUp = false;

    if (movedUp && !recentRecordsLoadArmed && recentRecordsLoaderNearViewport()) {
        armRecentRecordsLoader();
    }
    scheduleRecentRecordsGestureRelease();
}

function handleRecentRecordsTouchCancel() {
    recentRecordsTouchStartY = null;
    recentRecordsTouchMovedUp = false;
    scheduleRecentRecordsGestureRelease();
}

function handleRecentRecordsWheel(event) {
    if (event.deltaY <= 0 || recentRecordsState.loading ||
        recentRecordsState.exhausted || !recentRecordsLoaderNearViewport()) {
        return;
    }
    if (!recentRecordsLoadArmed) {
        scheduleRecentRecordsArm();
        return;
    }
    if (recentRecordsGestureTriggered) return;

    recentRecordsGestureTriggered = true;
    loadMoreRecentRecords();
}

function recentRecordsLoaderNearViewport() {
    const sentinel = document.getElementById('recent-records-load-more');
    if (!sentinel || sentinel.hidden) return false;
    const rect = sentinel.getBoundingClientRect();
    return rect.top <= window.innerHeight + 80 && rect.bottom >= 0;
}

function scheduleRecentRecordsArm() {
    if (recentRecordsLoadArmed || recentRecordsState.loading ||
        recentRecordsState.exhausted || !recentRecordsLoaderNearViewport()) {
        return;
    }
    clearTimeout(recentRecordsArmTimer);
    recentRecordsArmTimer = setTimeout(() => {
        armRecentRecordsLoader();
    }, RECENT_RECORDS_ARM_DELAY);
}

function armRecentRecordsLoader() {
    if (recentRecordsLoadArmed || recentRecordsState.loading ||
        recentRecordsState.exhausted || !recentRecordsLoaderNearViewport()) {
        return;
    }
    recentRecordsLoadArmed = true;
    updateRecentRecordsLoader();
}

function disarmRecentRecordsLoader() {
    clearTimeout(recentRecordsArmTimer);
    if (!recentRecordsLoadArmed || recentRecordsState.loading) return;
    recentRecordsLoadArmed = false;
    updateRecentRecordsLoader();
}

function scheduleRecentRecordsGestureRelease(delay = 80) {
    clearTimeout(recentRecordsGestureTimer);
    recentRecordsGestureTimer = setTimeout(() => {
        if (recentRecordsState.loading) {
            return;
        }
        recentRecordsGestureTriggered = false;
    }, delay);
}

function recentRecordsBabyId() {
    return Number(document.documentElement.dataset.activeBabyId) || 0;
}

function recentRecordsUrl(limit, offset, babyId) {
    const params = new URLSearchParams({
        limit: String(limit),
        offset: String(offset),
    });
    if (babyId > 0) params.set('baby_id', String(babyId));
    return `/api/records/recent?${params.toString()}`;
}

function uniqueRecentRecords(records) {
    const seen = new Set();
    return records.filter(record => {
        const id = Number(record?.id);
        if (!id || seen.has(id)) return false;
        seen.add(id);
        return true;
    });
}

function setRecentRecordsLoading(loading) {
    recentRecordsState.loading = loading;
    updateRecentRecordsLoader();
}

function updateRecentRecordsLoader() {
    const sentinel = document.getElementById('recent-records-load-more');
    if (!sentinel) return;

    const hasRecords = recentRecordsState.records.length > 0;
    const canLoadMore = !recentRecordsState.exhausted &&
        recentRecordsState.records.length < RECENT_RECORDS_MAX;
    sentinel.hidden = !hasRecords || (!canLoadMore && !recentRecordsState.loading);
    sentinel.disabled = recentRecordsState.loading;
    sentinel.setAttribute('aria-busy', recentRecordsState.loading ? 'true' : 'false');
    sentinel.dataset.state = recentRecordsState.loading
        ? 'loading'
        : (recentRecordsLoadArmed ? 'armed' : 'idle');

    const label = sentinel.querySelector('[data-recent-load-label]');
    if (label) {
        label.textContent = recentRecordsState.loading
            ? '正在加载更多'
            : (recentRecordsLoadArmed ? '再上滑一次加载' : '上滑准备加载');
    }
}

async function resetRecentRecordsList() {
    const container = document.getElementById('recent-records');
    if (!container) return;

    clearTimeout(recentRecordsGestureTimer);
    clearTimeout(recentRecordsArmTimer);
    recentRecordsGestureTriggered = false;
    recentRecordsLoadArmed = false;
    recentRecordsTouchStartY = null;
    recentRecordsTouchMovedUp = false;
    recentRecordsLastScrollY = window.scrollY;
    const requestId = ++recentRecordsRequestId;
    Object.assign(recentRecordsState, {
        babyId: recentRecordsBabyId(),
        records: [],
        total: 0,
        loading: true,
        exhausted: false,
        error: '',
    });
    renderRecentRecords();

    try {
        const payload = await api(recentRecordsUrl(
            RECENT_RECORDS_BATCH_SIZE,
            0,
            recentRecordsState.babyId,
        ));
        if (requestId !== recentRecordsRequestId) return;
        const records = uniqueRecentRecords(Array.isArray(payload?.data) ? payload.data : []);
        recentRecordsState.records = records;
        recentRecordsState.total = Number(payload?.total) || 0;
        recentRecordsState.exhausted = !payload?.has_more ||
            records.length >= recentRecordsState.total;
    } catch (error) {
        if (requestId !== recentRecordsRequestId) return;
        recentRecordsState.exhausted = true;
        recentRecordsState.error = error.message || '加载最近记录失败';
    } finally {
        if (requestId !== recentRecordsRequestId) return;
        setRecentRecordsLoading(false);
        renderRecentRecords();
    }
}

async function refreshRecentRecords({ preserveCount = true } = {}) {
    const container = document.getElementById('recent-records');
    if (!container) return;
    const babyId = recentRecordsBabyId();
    if (!preserveCount || recentRecordsState.records.length === 0 ||
        recentRecordsState.babyId !== babyId) {
        await resetRecentRecordsList();
        return;
    }

    const requestId = ++recentRecordsRequestId;
    const limit = Math.min(
        RECENT_RECORDS_MAX,
        Math.max(RECENT_RECORDS_BATCH_SIZE, recentRecordsState.records.length),
    );
    clearTimeout(recentRecordsArmTimer);
    recentRecordsLoadArmed = false;
    recentRecordsGestureTriggered = false;
    setRecentRecordsLoading(true);
    try {
        const payload = await api(recentRecordsUrl(limit, 0, babyId));
        if (requestId !== recentRecordsRequestId) return;
        const records = uniqueRecentRecords(Array.isArray(payload?.data) ? payload.data : []);
        recentRecordsState.babyId = babyId;
        recentRecordsState.records = records;
        recentRecordsState.total = Number(payload?.total) || 0;
        recentRecordsState.error = '';
        recentRecordsState.exhausted = !payload?.has_more ||
            records.length >= recentRecordsState.total ||
            records.length >= RECENT_RECORDS_MAX;
    } catch (error) {
        console.error('刷新最近记录失败:', error);
    } finally {
        if (requestId === recentRecordsRequestId) {
            setRecentRecordsLoading(false);
            renderRecentRecords();
        }
    }
}

async function loadMoreRecentRecords() {
    if (recentRecordsState.loading || recentRecordsState.exhausted) return;
    const container = document.getElementById('recent-records');
    if (!container || recentRecordsState.records.length === 0) return;

    const babyId = recentRecordsBabyId();
    if (recentRecordsState.babyId !== babyId) {
        await resetRecentRecordsList();
        return;
    }

    const remaining = RECENT_RECORDS_MAX - recentRecordsState.records.length;
    if (remaining <= 0) {
        recentRecordsState.exhausted = true;
        updateRecentRecordsLoader();
        return;
    }

    const requestId = ++recentRecordsRequestId;
    const offset = recentRecordsState.records.length;
    clearTimeout(recentRecordsArmTimer);
    recentRecordsLoadArmed = false;
    setRecentRecordsLoading(true);
    try {
        const payload = await api(recentRecordsUrl(
            Math.min(RECENT_RECORDS_BATCH_SIZE, remaining),
            offset,
            babyId,
        ));
        if (requestId !== recentRecordsRequestId) return;
        const incoming = uniqueRecentRecords(Array.isArray(payload?.data) ? payload.data : []);
        const loadedIds = new Set(recentRecordsState.records.map(record => Number(record.id)));
        const appended = incoming.filter(record => !loadedIds.has(Number(record.id)));
        recentRecordsState.records = [...recentRecordsState.records, ...appended];
        recentRecordsState.total = Number(payload?.total) || recentRecordsState.total;
        recentRecordsState.error = '';
        recentRecordsState.exhausted = !payload?.has_more ||
            appended.length === 0 ||
            recentRecordsState.records.length >= recentRecordsState.total ||
            recentRecordsState.records.length >= RECENT_RECORDS_MAX;
        appendRecentRecordCards(appended);
    } catch (error) {
        if (requestId === recentRecordsRequestId) {
            console.error('加载更多最近记录失败:', error);
            showToast(error.message || '加载更多记录失败', 'error');
        }
    } finally {
        if (requestId === recentRecordsRequestId) {
            setRecentRecordsLoading(false);
            scheduleRecentRecordsGestureRelease();
        }
    }
}

function recentRecordCard(r) {
    const badgeMap = { feed: 'badge-feed', excrete: 'badge-excrete', symptom: 'badge-symptom', supplement: 'badge-supplement' };
    const typeClass = badgeMap[r.type] || 'badge-symptom';
    const bgMap = { feed: 'bg-blue-500/10', excrete: 'bg-amber-500/10', symptom: 'bg-red-500/10', supplement: 'bg-emerald-500/10' };
    const iconMap = { feed: 'droplets', excrete: 'circle-dot', symptom: 'heart-pulse', supplement: 'pill' };
    const colorMap = { feed: 'text-blue-400', excrete: 'text-amber-400', symptom: 'text-red-400', supplement: 'text-emerald-400' };
    const detail = buildRecordDetail(r);

    return `
    <div class="card recent-record-card flex items-center gap-3 py-3 px-4 fade-in">
        <div class="w-8 h-8 rounded-lg flex items-center justify-center flex-shrink-0 ${bgMap[r.type] || bgMap.symptom}">
            <i data-lucide="${iconMap[r.type] || iconMap.symptom}" class="w-4 h-4 ${colorMap[r.type] || colorMap.symptom}"></i>
        </div>
        <div class="flex-1 min-w-0">
            <div class="flex items-center gap-2">
                <span class="text-sm text-text-primary">${esc(typeLabel(r.type, r.sub_type))}</span>
                <span class="text-xs px-1.5 py-0.5 rounded border ${typeClass}">${TYPE_LABELS[r.type]}</span>
            </div>
            <p class="text-xs text-text-muted mt-0.5">${esc(detail)}</p>
        </div>
        <div class="flex items-center gap-1 flex-shrink-0">
            <span class="font-mono text-xs text-text-muted">${formatTime(r.timestamp)}</span>
            <button type="button" class="record-row-action text-text-muted hover:text-amber-400 transition-colors" onclick="openEditModal(${r.id}, onDashboardEditSaved)" aria-label="编辑记录" title="编辑">
                <i data-lucide="pencil" class="w-3.5 h-3.5" aria-hidden="true"></i>
            </button>
            <button type="button" class="record-row-action text-text-muted hover:text-red-400 transition-colors" onclick="deleteDashboardRecord(${r.id})" aria-label="删除记录" title="删除">
                <i data-lucide="trash-2" class="w-3.5 h-3.5" aria-hidden="true"></i>
            </button>
        </div>
    </div>`;
}

function appendRecentRecordCards(records) {
    const container = document.getElementById('recent-records');
    if (!container || records.length === 0) return;
    if (!recentRecordsState.records.length) {
        renderRecentRecords();
        return;
    }
    container.insertAdjacentHTML('beforeend', records.map(recentRecordCard).join(''));
    lucide.createIcons();
    updateRecentRecordsLoader();
}

function renderRecentRecords() {
    const container = document.getElementById('recent-records');
    if (!container) return;
    if (recentRecordsState.records.length === 0) {
        const message = recentRecordsState.loading
            ? '加载中...'
            : (recentRecordsState.error || '暂无记录');
        container.innerHTML = `<div class="card text-center text-text-muted text-sm py-8"><p>${esc(message)}</p></div>`;
        updateRecentRecordsLoader();
        return;
    }

    container.innerHTML = recentRecordsState.records.map(recentRecordCard).join('');
    lucide.createIcons();
    updateRecentRecordsLoader();
}

function buildRecordDetail(r) {
    const parts = [];
    if (r.amount) {
        // 辅食使用自定义单位，其他默认 ml
        const unit = (r.sub_type === 'solid_food' && r.food_unit) ? r.food_unit : 'ml';
        parts.push(`${r.amount}${unit}`);
    }
    if (r.duration) parts.push(`${r.duration}分钟`);
    if (r.temperature) parts.push(`${r.temperature}°C`);
    if (r.color) parts.push(r.color);
    if (r.consistency) parts.push(r.consistency);
    if (r.note) parts.push(r.note);
    return parts.join(' · ') || '--';
}

function onDashboardEditSaved(data) {
    // 编辑后 API 直接返回概览数据，无需二次 GET 请求
    if (data && data.total_feed_ml !== undefined) {
        dashboardData = data;
        renderDashboard(data);
        refreshRecentRecords({ preserveCount: true });
    } else {
        // 兜底：如果返回数据不包含概览，则重新请求
        refreshDashboard();
    }
}

async function deleteDashboardRecord(id) {
    if (!await showConfirm('确定删除此记录？', { confirmText: '删除', danger: true })) return;
    try {
        const data = await api(`/api/records/${id}?date=${getLocalDate()}`, { method: 'DELETE' });
        showToast('已删除');
        // 删除后 API 直接返回概览数据，无需二次 GET 请求
        if (data && data.total_feed_ml !== undefined) {
            dashboardData = data;
            renderDashboard(data);
            await refreshRecentRecords({ preserveCount: true });
        } else {
            await refreshDashboard({ resetRecentRecords: false });
        }
    } catch (e) {
        showToast(e.message || '删除失败');
    }
}
