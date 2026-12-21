// ── Admin Page ───────────────────────────────────────────
const SUB_TYPES = {
    feed: [
        { value: 'breast_left', label: '母乳(左)' },
        { value: 'breast_right', label: '母乳(右)' },
        { value: 'formula', label: '配方奶' },
        { value: 'water', label: '水' },
        { value: 'solid_food', label: '辅食' },
        { value: '_custom', label: '自定义...' },
    ],
    excrete: [
        { value: 'urine', label: '尿' },
        { value: 'stool', label: '便' },
        { value: 'both', label: '尿+便' },
    ],
    symptom: [
        { value: 'vomit', label: '呕吐' },
        { value: 'fever', label: '发热' },
        { value: 'jaundice', label: '黄疸' },
        { value: 'rash', label: '皮疹' },
        { value: '_custom', label: '自定义...' },
    ],
    supplement: [
        { value: 'vitamin_d', label: '维D' },
        { value: 'vitamin_ad', label: '维AD' },
        { value: 'iron', label: '铁剂' },
        { value: 'calcium', label: '钙剂' },
        { value: 'dha', label: 'DHA' },
        { value: 'probiotics', label: '益生菌' },
        { value: '_custom', label: '自定义...' },
    ]
};

let _adminEventsInit = false;
let _cachedUsers = [];
let _elderDraftUserId = null;
let _elderDraftEnabled = false;

const ELDER_PRESETS = {
    gentle: { ui: 110, text: 125, label: '轻量' },
    comfortable: { ui: 120, text: 150, label: '舒适' },
    large: { ui: 130, text: 180, label: '大字' },
};

function initAdmin() {
    Promise.all([
        loadBabies(),
        loadSettings(),
        loadSyncSettings(),
        loadStats(),
        loadUsers(),
        loadButtons(),
        loadLogs(),
        loadHaApiKey(),
        loadMcpConfig(),
        loadMcpApiKey(),
    ]);
    updateSubTypes();
    if (!_adminEventsInit) {
        _adminEventsInit = true;
        document.addEventListener('click', e => {
            const resetBtn = e.target.closest('[data-reset-pw]');
            if (resetBtn) showResetPasswordModal(parseInt(resetBtn.dataset.resetPw), resetBtn.dataset.resetName);
            const toggleMcpBtn = e.target.closest('[data-toggle-mcp]');
            if (toggleMcpBtn) toggleMcpService();
            const copyMcpKeyBtn = e.target.closest('[data-copy-mcp-key]');
            if (copyMcpKeyBtn) copyMcpApiKey();
            const generateMcpKeyBtn = e.target.closest('[data-generate-mcp-key]');
            if (generateMcpKeyBtn) generateMcpApiKey();
            const ownerPwBtn = e.target.closest('[data-change-admin-pw]');
            if (ownerPwBtn) showResetPasswordModal(parseInt(ownerPwBtn.dataset.adminId), ownerPwBtn.dataset.adminName);
            const renameBtn = e.target.closest('[data-rename-user]');
            if (renameBtn) showRenameUserModal(parseInt(renameBtn.dataset.renameUser), renameBtn.dataset.renameName);
            const elderModeBtn = e.target.closest('[data-elder-user]');
            if (elderModeBtn) showElderModeModal(Number(elderModeBtn.dataset.elderUser));
            const roleBtn = e.target.closest('[data-change-role]');
            if (roleBtn) changeUserRole(Number(roleBtn.dataset.userId), roleBtn.dataset.changeRole);
            const backupBeforeFullBtn = e.target.closest('[data-backup-before-full]');
            if (backupBeforeFullBtn) backupExport();
            const babyEditBtn = e.target.closest('[data-edit-baby]');
            if (babyEditBtn) showBabyModal(Number(babyEditBtn.dataset.editBaby));
            const babyDeleteBtn = e.target.closest('[data-delete-baby]');
            if (babyDeleteBtn) deleteBaby(Number(babyDeleteBtn.dataset.deleteBaby));
            const babyActivateBtn = e.target.closest('[data-activate-baby]');
            if (babyActivateBtn) window.BabySwitcher?.activate(Number(babyActivateBtn.dataset.activateBaby));
        });
        document.addEventListener('change', e => {
            const permissionInput = e.target.closest('[data-mcp-permission]');
            if (permissionInput) requestMcpPermissionChange(permissionInput.value);
            const presetInput = e.target.closest('[data-elder-preset]');
            if (presetInput) applyElderPreset(presetInput.value);
            if (e.target.closest('#sync-record-types, #sync-target-babies') && _syncSettings.enabled) {
                const settings = selectedSyncSettings(true);
                _syncSettings.record_types = settings.record_types;
                _syncSettings.target_baby_ids = settings.target_baby_ids;
                updateSyncSettingsUI();
            }
        });
        document.addEventListener('baby-tracker:baby-changed', event => {
            const babyId = Number(event.detail?.baby_id);
            if (babyId > 0) {
                _adminActiveBabyId = babyId;
                renderBabyList();
            }
            loadSyncSettings();
        });
    }
}

document.addEventListener('DOMContentLoaded', initAdmin);

// ── Users ────────────────────────────────────────────────
async function loadUsers() {
    try {
        const firstPage = await api('/api/users?pageSize=200');
        const users = [...apiItems(firstPage)];
        const totalPages = Math.max(1, Number(firstPage.pagination?.totalPages) || 1);
        for (let page = 2; page <= totalPages; page++) {
            const payload = await api(`/api/users?page=${page}&pageSize=200`);
            users.push(...apiItems(payload));
        }
        _cachedUsers = users;
        renderUsers(users);
    } catch (e) {
        document.getElementById('users-list').innerHTML =
            `<p class="text-red-400 text-sm text-center py-4">${e.message}</p>`;
    }
}

function renderUsers(users) {
    const container = document.getElementById('users-list');
    const adminPage = document.getElementById('admin-page');
    const isPrimaryAdmin = adminPage?.dataset.primaryAdmin === 'true';
    const currentUserId = Number(adminPage?.dataset.currentUserId);
    const pendingCount = users.filter(u => u.status === 'pending').length;
    const badge = document.getElementById('pending-badge');

    if (pendingCount > 0) {
        badge.style.display = 'inline';
        badge.textContent = `${pendingCount} 待审批`;
    } else {
        badge.style.display = 'none';
    }

    if (users.length === 0) {
        container.innerHTML = '<p class="text-text-muted text-sm text-center py-4">暂无用户</p>';
        return;
    }

    container.innerHTML = users.map(u => {
        const statusColors = {
            approved: 'text-accent bg-accent/10 border-accent/30',
            pending: 'text-amber-400 bg-amber-500/10 border-amber-500/30',
            rejected: 'text-red-400 bg-red-500/10 border-red-500/30'
        };
        const statusLabels = { approved: '已批准', pending: '待审批', rejected: '已拒绝' };
        const sc = statusColors[u.status] || statusColors.pending;
        const sl = statusLabels[u.status] || u.status;
        const displayName = u.nickname || u.username || '未命名成员';
        const roleBadge = u.is_primary_admin
            ? '<span class="user-role-badge is-primary">主管理员</span>'
            : (u.role === 'admin' ? '<span class="user-role-badge">管理员</span>' : '');
        const elderBadge = u.elder_mode
            ? `<span class="user-elder-badge" title="界面 ${Number(u.elder_ui_scale) || 100}%，文字 ${Number(u.elder_text_scale) || 100}%">长辈模式 · ${esc(elderPresetLabel(u))}</span>`
            : '';

        let actions = '';
        if (u.status === 'pending') {
            actions = `
                <button type="button" class="btn-secondary user-action text-xs text-accent" onclick="approveUser(${u.id})">批准</button>
                <button type="button" class="btn-secondary user-action text-xs text-red-400" onclick="rejectUser(${u.id})">拒绝</button>`;
        } else if (u.status === 'rejected') {
            actions = `<button type="button" class="btn-secondary user-action text-xs text-accent" onclick="approveUser(${u.id})">重新批准</button>`;
        }
        actions += `
            <button type="button" class="btn-secondary user-action user-action-feature text-xs"
                    data-elder-user="${u.id}" aria-label="配置${esc(displayName)}的长辈模式">
                <i data-lucide="accessibility" aria-hidden="true"></i>
                <span>长辈模式</span>
            </button>`;
        if (isPrimaryAdmin && !u.is_primary_admin) {
            if (u.role === 'admin') {
                actions += `
                    <button type="button" class="btn-secondary user-action user-action-feature text-xs"
                            data-change-role="user" data-user-id="${u.id}"
                            aria-label="取消${esc(displayName)}的管理员权限">
                        <i data-lucide="shield-minus" aria-hidden="true"></i>
                        <span>取消管理员</span>
                    </button>`;
            } else if (u.status === 'approved') {
                actions += `
                    <button type="button" class="btn-secondary user-action user-action-feature text-xs text-accent"
                            data-change-role="admin" data-user-id="${u.id}"
                            aria-label="将${esc(displayName)}提升为管理员">
                        <i data-lucide="shield-plus" aria-hidden="true"></i>
                        <span>提升为管理员</span>
                    </button>`;
            }
        }
        actions += `<button type="button" class="btn-secondary user-action text-xs" data-rename-user="${u.id}" data-rename-name="${esc(u.username)}">改名</button>`;
        const canResetPassword = isPrimaryAdmin || u.role !== 'admin' || Number(u.id) === currentUserId;
        if (canResetPassword) {
            actions += `<button type="button" class="btn-secondary user-action text-xs" data-reset-pw="${u.id}" data-reset-name="${esc(u.nickname || u.username)}">改密</button>`;
        }
        if (u.role !== 'admin') {
            actions += `<button type="button" class="btn-secondary user-action text-xs hover:text-red-400 hover:border-red-500/30" onclick="deleteUser(${u.id})">删除</button>`;
        }

        return `
        <div class="user-row rounded-lg bg-base border border-border">
            <div class="user-summary">
                <div class="w-8 h-8 rounded-full bg-accent/10 flex items-center justify-center text-accent text-xs font-bold flex-shrink-0">
                    ${esc((u.nickname || u.username || '?')[0])}
                </div>
                <div class="flex-1 min-w-0">
                    <div class="user-badges">
                        <span class="text-sm text-text-primary user-display-name">${esc(displayName)}</span>
                        ${roleBadge}
                        <span class="text-xs px-1.5 py-0.5 rounded border flex-shrink-0 ${sc}">${sl}</span>
                        ${elderBadge}
                    </div>
                    <p class="text-xs text-text-muted user-meta">${esc(u.username)} · ${esc(u.created_at || '')}</p>
                </div>
            </div>
            <div class="user-actions">${actions}</div>
        </div>`;
    }).join('');
    window.lucide?.createIcons();
}

function elderPresetLabel(user) {
    const uiScale = Number(user.elder_ui_scale) || 100;
    const textScale = Number(user.elder_text_scale) || 100;
    const matched = Object.values(ELDER_PRESETS).find(preset =>
        preset.ui === uiScale && preset.text === textScale);
    return matched?.label || '自定义';
}

async function changeUserRole(userId, role) {
    const user = _cachedUsers.find(item => Number(item.id) === Number(userId));
    if (!user) return;
    const displayName = user.nickname || user.username || '该成员';
    const promoting = role === 'admin';
    const confirmed = await showConfirm(
        promoting
            ? `确定将“${displayName}”提升为管理员？提升后可进入管理页并使用管理功能。`
            : `确定取消“${displayName}”的管理员权限？`,
        {
            confirmText: promoting ? '提升为管理员' : '取消管理员',
            danger: !promoting,
        },
    );
    if (!confirmed) return;
    try {
        await api(`/api/users/${userId}`, {
            method: 'PATCH',
            body: JSON.stringify({ role }),
        });
        showToast(promoting ? '已提升为管理员' : '已取消管理员权限');
        loadUsers();
    } catch (error) {
        showToast(error.message || '修改管理员权限失败', 'error');
    }
}

function setElderModeToggle(enabled) {
    _elderDraftEnabled = Boolean(enabled);
    const toggle = document.getElementById('elder-mode-toggle');
    const controls = document.getElementById('elder-mode-controls');
    toggle?.setAttribute('aria-checked', String(_elderDraftEnabled));
    if (controls) controls.disabled = !_elderDraftEnabled;
    const statusCopy = document.getElementById('elder-mode-status-copy');
    if (statusCopy) {
        statusCopy.textContent = _elderDraftEnabled
            ? '已开启，可继续选择档位和自定义比例'
            : '开启后切换档位或自定义界面与文字大小';
    }
}

function applyElderPreset(presetName) {
    const preset = ELDER_PRESETS[presetName];
    if (!preset) return;
    document.getElementById('elder-ui-scale').value = String(preset.ui);
    document.getElementById('elder-text-scale').value = String(preset.text);
    updateElderModePreview();
}

function updateElderModePreview() {
    const uiScale = Number(document.getElementById('elder-ui-scale')?.value) || 100;
    const textScale = Number(document.getElementById('elder-text-scale')?.value) || 100;
    const uiOutput = document.getElementById('elder-ui-output');
    const textOutput = document.getElementById('elder-text-output');
    if (uiOutput) uiOutput.textContent = `${uiScale}%`;
    if (textOutput) textOutput.textContent = `${textScale}%`;

    const matchedPreset = Object.entries(ELDER_PRESETS).find(([, preset]) =>
        preset.ui === uiScale && preset.text === textScale);
    document.querySelectorAll('[data-elder-preset]').forEach(input => {
        input.checked = Boolean(matchedPreset && input.value === matchedPreset[0]);
    });

    const preview = document.querySelector('.elder-preview');
    if (preview) {
        preview.style.setProperty('--preview-ui-scale', String(uiScale / 100));
        preview.style.setProperty('--preview-text-scale', String(textScale / 100));
    }
}

function showElderModeModal(userId) {
    const user = _cachedUsers.find(item => Number(item.id) === Number(userId));
    if (!user) return;
    _elderDraftUserId = Number(user.id);

    let uiScale = Number(user.elder_ui_scale) || 100;
    let textScale = Number(user.elder_text_scale) || 100;
    if (!user.elder_mode && uiScale === 100 && textScale === 100) {
        uiScale = ELDER_PRESETS.comfortable.ui;
        textScale = ELDER_PRESETS.comfortable.text;
    }

    document.getElementById('elder-mode-user-name').textContent = user.nickname || user.username || '该成员';
    document.getElementById('elder-ui-scale').value = String(uiScale);
    document.getElementById('elder-text-scale').value = String(textScale);
    setElderModeToggle(Boolean(user.elder_mode));
    updateElderModePreview();

    const modal = document.getElementById('elder-mode-modal');
    openAppModal(modal, {
        focusSelector: '#elder-mode-toggle',
        onDismiss: closeElderModeModal,
    });
}

function closeElderModeModal() {
    const modal = document.getElementById('elder-mode-modal');
    if (modal) closeAppModal(modal);
    _elderDraftUserId = null;
}

function toggleElderModeDraft() {
    setElderModeToggle(!_elderDraftEnabled);
}

async function saveElderMode() {
    if (!_elderDraftUserId) return;
    const saveButton = document.getElementById('elder-mode-save');
    const uid = _elderDraftUserId;
    const payload = {
        elder_mode: _elderDraftEnabled,
        elder_ui_scale: Number(document.getElementById('elder-ui-scale').value),
        elder_text_scale: Number(document.getElementById('elder-text-scale').value),
    };
    if (saveButton) {
        saveButton.disabled = true;
        saveButton.setAttribute('aria-busy', 'true');
    }
    try {
        await api(`/api/users/${uid}`, {
            method: 'PATCH',
            body: JSON.stringify(payload),
        });
        const isCurrentUser = Number(document.getElementById('admin-page')?.dataset.currentUserId) === uid;
        showToast(_elderDraftEnabled ? '长辈模式已开启' : '长辈模式已关闭');
        if (isCurrentUser) {
            window.location.reload();
            return;
        }
        closeElderModeModal();
        loadUsers();
    } catch (error) {
        showToast(error.message || '保存长辈模式失败', 'error');
    } finally {
        if (saveButton) {
            saveButton.disabled = false;
            saveButton.removeAttribute('aria-busy');
        }
    }
}

async function approveUser(id) {
    await api(`/api/users/${id}`, {
        method: 'PATCH',
        body: JSON.stringify({ status: 'approved' }),
    });
    showToast('已批准');
    loadUsers();
    loadStats();
}

async function rejectUser(id) {
    await api(`/api/users/${id}`, {
        method: 'PATCH',
        body: JSON.stringify({ status: 'rejected' }),
    });
    showToast('已拒绝');
    loadUsers();
}

async function deleteUser(id) {
    if (!await showConfirm('确定删除此用户？', { confirmText: '删除', danger: true })) return;
    await api(`/api/users/${id}`, { method: 'DELETE' });
    showToast('已删除');
    loadUsers();
}

// ── Quick Buttons ────────────────────────────────────────
let _cachedButtons = [];

async function loadButtons() {
    const container = document.getElementById('buttons-list');
    const count = document.getElementById('quick-buttons-count');
    if (!container) return;
    container.setAttribute('aria-busy', 'true');
    if (count) count.textContent = '正在同步';
    try {
        const buttons = apiItems(await api('/api/quick-buttons'));
        _cachedButtons = buttons;
        renderButtons(buttons);
    } catch (error) {
        renderButtonsError(error);
    }
}

function renderButtonsError(error) {
    const container = document.getElementById('buttons-list');
    const count = document.getElementById('quick-buttons-count');
    if (!container) return;
    container.setAttribute('aria-busy', 'false');
    if (count) count.textContent = '加载失败';
    const detail = error instanceof Error && error.message ? error.message : '请稍后重试';
    container.innerHTML = `
        <div class="quick-buttons-state" role="alert">
            <span class="quick-buttons-state-icon" aria-hidden="true"><i data-lucide="circle-alert"></i></span>
            <div class="quick-buttons-state-copy">
                <p>无法加载快速记录按钮</p>
                <span>${esc(detail)}</span>
            </div>
            <button type="button" class="btn-secondary quick-buttons-retry">重新加载</button>
        </div>`;
    container.querySelector('.quick-buttons-retry')?.addEventListener('click', loadButtons, { once: true });
    lucide.createIcons();
}

function renderButtons(buttons) {
    const container = document.getElementById('buttons-list');
    const count = document.getElementById('quick-buttons-count');
    if (!container) return;
    container.setAttribute('aria-busy', 'false');
    if (count) count.textContent = `${buttons.length} 个按钮`;

    if (buttons.length === 0) {
        container.innerHTML = `
            <div class="quick-buttons-empty">
                <span class="quick-buttons-empty-icon" aria-hidden="true"><i data-lucide="plus-circle"></i></span>
                <p>暂无快速记录按钮</p>
            </div>`;
        lucide.createIcons();
        return;
    }

    const typeLabels = { feed: '喂养', excrete: '排泄', symptom: '症状', supplement: '补充' };
    const typeIcons = { feed: 'droplets', excrete: 'circle-dot', symptom: 'heart-pulse', supplement: 'pill' };

    container.innerHTML = buttons.map((b, i) => `
        <article class="quick-button-row ${b.is_active ? '' : 'is-disabled'}">
            <div class="quick-button-order" role="group" aria-label="${esc(b.label)}排序">
                <button type="button" class="quick-button-order-button" onclick="moveButton(${b.id}, -1)" title="上移" aria-label="上移${esc(b.label)}" ${i === 0 ? 'disabled' : ''}>
                    <i data-lucide="chevron-up" aria-hidden="true"></i>
                </button>
                <button type="button" class="quick-button-order-button" onclick="moveButton(${b.id}, 1)" title="下移" aria-label="下移${esc(b.label)}" ${i === buttons.length - 1 ? 'disabled' : ''}>
                    <i data-lucide="chevron-down" aria-hidden="true"></i>
                </button>
            </div>
            <div class="quick-button-main">
                <h3 class="quick-button-label" title="${esc(b.label)}">${esc(b.label)}</h3>
                <div class="quick-button-meta">
                    <span class="quick-button-state ${b.is_active ? 'is-active' : 'is-inactive'}">${b.is_active ? '启用' : '禁用'}</span>
                    <span class="quick-button-type" data-type="${esc(b.type)}">
                        <i data-lucide="${typeIcons[b.type] || 'circle-dot'}" aria-hidden="true"></i>
                        ${typeLabels[b.type] || '记录'}
                    </span>
                    <span class="quick-button-order-label">排序 ${b.sort_order}</span>
                    ${b.amount ? `<span class="quick-button-amount">${esc(b.amount)}${b.sub_type === 'solid_food' ? esc(b.food_unit || 'g') : 'ml'}</span>` : ''}
                </div>
            </div>
            <div class="quick-button-actions" role="group" aria-label="${esc(b.label)}操作">
                <button type="button" class="btn-secondary quick-button-action" onclick="showEditButtonModal(${b.id})" title="编辑" aria-label="编辑${esc(b.label)}">
                    <i data-lucide="pencil" aria-hidden="true"></i>
                </button>
                <button type="button" class="btn-secondary quick-button-action" onclick="toggleButton(${b.id}, ${b.is_active ? 0 : 1})" title="${b.is_active ? '禁用' : '启用'}" aria-label="${b.is_active ? '禁用' : '启用'}${esc(b.label)}">
                    <i data-lucide="${b.is_active ? 'eye-off' : 'eye'}" aria-hidden="true"></i>
                </button>
                <button type="button" class="btn-danger quick-button-action is-danger" onclick="deleteButton(${b.id})" title="删除" aria-label="删除${esc(b.label)}">
                    <i data-lucide="trash-2" aria-hidden="true"></i>
                </button>
            </div>
        </article>
    `).join('');
    lucide.createIcons();
}

async function toggleButton(id, isActive) {
    await api(`/api/quick-buttons/${id}`, {
        method: 'PATCH',
        body: JSON.stringify({ is_active: isActive })
    });
    loadButtons();
}

async function moveButton(id, direction) {
    // direction: -1 上移, +1 下移
    const buttons = apiItems(await api('/api/quick-buttons'));
    const idx = buttons.findIndex(b => b.id === id);
    if (idx < 0) return;
    const targetIdx = idx + direction;
    if (targetIdx < 0 || targetIdx >= buttons.length) return;
    // 交换位置
    [buttons[idx], buttons[targetIdx]] = [buttons[targetIdx], buttons[idx]];
    // 提交新的排序
    await api('/api/quick-buttons/reorder', {
        method: 'POST',
        body: JSON.stringify({ ids: buttons.map(b => b.id) })
    });
    loadButtons();
}

async function deleteButton(id) {
    if (!await showConfirm('确定删除此按钮？', { confirmText: '删除', danger: true })) return;
    await api(`/api/quick-buttons/${id}`, { method: 'DELETE' });
    showToast('已删除');
    loadButtons();
}

let _editingButtonId = null;

function showAddButtonModal() {
    _editingButtonId = null;
    const m = document.getElementById('add-btn-modal');
    document.getElementById('btn-modal-title').textContent = '添加快速记录按钮';
    document.getElementById('btn-modal-submit').textContent = '添加';
    document.getElementById('new-btn-type').value = 'feed';
    document.getElementById('new-btn-label').value = '';
    document.getElementById('new-btn-amount').value = '0';
    document.getElementById('new-btn-order').value = '0';
    document.getElementById('custom-subtype-input').value = '';
    // 重置辅食单位
    const unitSel = document.getElementById('btn-food-unit');
    const unitCustom = document.getElementById('btn-food-unit-custom');
    if (unitSel) unitSel.value = 'g';
    if (unitCustom) { unitCustom.value = ''; unitCustom.classList.add('hidden'); }
    updateSubTypes();
    openAppModal(m, {
        focusSelector: '#new-btn-type-trigger, #new-btn-type',
        onDismiss: closeAddButtonModal,
    });
}

function showEditButtonModal(id) {
    const btn = _cachedButtons.find(b => b.id === id);
    if (!btn) return;
    _editingButtonId = id;
    const m = document.getElementById('add-btn-modal');
    document.getElementById('btn-modal-title').textContent = '编辑快速记录按钮';
    document.getElementById('btn-modal-submit').textContent = '保存';
    document.getElementById('new-btn-type').value = btn.type;
    updateSubTypes();
    const sel = document.getElementById('new-btn-subtype');
    const knownValues = new Set((SUB_TYPES[btn.type] || []).map(s => s.value));
    if (btn.sub_type && !knownValues.has(btn.sub_type)) {
        sel.innerHTML += `<option value="${esc(btn.sub_type)}" selected>${esc(btn.sub_type)}</option>`;
    } else {
        sel.value = btn.sub_type;
    }
    onSubTypeChange();
    if (sel.value === '_custom' && btn.sub_type !== '_custom') {
        document.getElementById('custom-subtype-input').value = btn.sub_type;
    } else if (btn.sub_type && !knownValues.has(btn.sub_type)) {
        document.getElementById('custom-subtype-wrap').classList.add('hidden');
    }
    document.getElementById('new-btn-label').value = btn.label || '';
    document.getElementById('new-btn-amount').value = btn.amount || 0;
    document.getElementById('new-btn-order').value = btn.sort_order || 0;
    // 加载辅食单位
    _loadFoodUnitUI(btn.food_unit || '');
    _updateBtnAmountLabel();
    openAppModal(m, {
        focusSelector: '#new-btn-type-trigger, #new-btn-type',
        onDismiss: closeAddButtonModal,
    });
}

function closeAddButtonModal() {
    _editingButtonId = null;
    const m = document.getElementById('add-btn-modal');
    closeAppModal(m);
}

function updateSubTypes() {
    const type = document.getElementById('new-btn-type').value;
    const sel = document.getElementById('new-btn-subtype');
    const opts = SUB_TYPES[type] || [];
    sel.innerHTML = opts.map(s => `<option value="${s.value}">${s.label}</option>`).join('');
    onSubTypeChange();
}

function onSubTypeChange() {
    const sel = document.getElementById('new-btn-subtype');
    const wrap = document.getElementById('custom-subtype-wrap');
    if (wrap) {
        wrap.classList.toggle('hidden', sel.value !== '_custom');
    }
    // 辅食单位选择器显示
    const foodUnitWrap = document.getElementById('food-unit-wrap');
    if (foodUnitWrap) {
        foodUnitWrap.classList.toggle('hidden', sel.value !== 'solid_food');
    }
    _updateBtnAmountLabel();
}

// 辅食单位选择器：自定义切换
function onFoodUnitChange() {
    const unitSel = document.getElementById('btn-food-unit');
    const customInput = document.getElementById('btn-food-unit-custom');
    if (!unitSel || !customInput) return;
    if (unitSel.value === '_custom') {
        customInput.classList.remove('hidden');
        customInput.focus();
    } else {
        customInput.classList.add('hidden');
        customInput.value = '';
    }
    _updateBtnAmountLabel();
}

// 加载已有 food_unit 到 UI
function _loadFoodUnitUI(curUnit) {
    const unitSel = document.getElementById('btn-food-unit');
    const customInput = document.getElementById('btn-food-unit-custom');
    if (!unitSel || !customInput) return;
    const presets = ['g', '勺', '块'];
    if (presets.includes(curUnit)) {
        unitSel.value = curUnit;
        customInput.classList.add('hidden');
        customInput.value = '';
    } else if (curUnit) {
        unitSel.value = '_custom';
        customInput.classList.remove('hidden');
        customInput.value = curUnit;
    } else {
        unitSel.value = 'g';
        customInput.classList.add('hidden');
        customInput.value = '';
    }
    // 控制整体 wrap 显隐
    const sel = document.getElementById('new-btn-subtype');
    const foodUnitWrap = document.getElementById('food-unit-wrap');
    if (foodUnitWrap && sel) {
        foodUnitWrap.classList.toggle('hidden', sel.value !== 'solid_food');
    }
}

// 更新预设量标签单位
function _updateBtnAmountLabel() {
    const sel = document.getElementById('new-btn-subtype');
    const label = document.getElementById('btn-amount-label');
    if (!sel || !label) return;
    if (sel.value === 'solid_food') {
        const unitSel = document.getElementById('btn-food-unit');
        const customInput = document.getElementById('btn-food-unit-custom');
        let unit = 'g';
        if (unitSel) {
            if (unitSel.value === '_custom' && customInput && customInput.value) {
                unit = customInput.value;
            } else if (unitSel.value !== '_custom') {
                unit = unitSel.value;
            }
        }
        label.textContent = `预设量 (${unit}，0=不预设)`;
    } else {
        label.textContent = '预设量 (ml，0=不预设)';
    }
}

async function addButton() {
    let subType = document.getElementById('new-btn-subtype').value;
    if (subType === '_custom') {
        subType = document.getElementById('custom-subtype-input').value.trim();
        if (!subType) {
            showToast('请输入自定义子类型名称');
            return;
        }
    }
    // 解析辅食计量单位
    let foodUnit = '';
    if (subType === 'solid_food') {
        const unitSel = document.getElementById('btn-food-unit');
        const customInput = document.getElementById('btn-food-unit-custom');
        if (unitSel && unitSel.value === '_custom') {
            foodUnit = customInput ? customInput.value.trim() : '';
            if (!foodUnit) {
                showToast('请输入或选择辅食计量单位');
                return;
            }
        } else if (unitSel) {
            foodUnit = unitSel.value;
        } else {
            foodUnit = 'g';
        }
    }
    const data = {
        type: document.getElementById('new-btn-type').value,
        sub_type: subType,
        label: document.getElementById('new-btn-label').value.trim(),
        amount: parseInt(document.getElementById('new-btn-amount').value) || 0,
        sort_order: parseInt(document.getElementById('new-btn-order').value) || 0,
        is_active: 1,
        food_unit: foodUnit
    };
    if (!data.label) {
        showToast('请输入显示标签');
        return;
    }
    try {
        if (_editingButtonId) {
            data.is_active = _cachedButtons.find(b => b.id === _editingButtonId)?.is_active ?? 1;
            await api(`/api/quick-buttons/${_editingButtonId}`, { method: 'PATCH', body: JSON.stringify(data) });
            showToast('按钮已更新');
        } else {
            await api('/api/quick-buttons', { method: 'POST', body: JSON.stringify(data) });
            showToast('按钮已添加');
        }
        closeAddButtonModal();
        loadButtons();
    } catch (e) {
        showToast(e.message);
    }
}

// ── Babies ───────────────────────────────────────────────
let _adminBabies = [];
let _adminActiveBabyId = 0;
let _adminBabiesLoadPromise = null;
let _syncSettings = { enabled: false, sync_edits: false, sync_deletes: false, record_types: [], target_baby_ids: [] };
let _persistedSyncSettings = { enabled: false, sync_edits: false, sync_deletes: false, record_types: [], target_baby_ids: [] };
let _syncSettingsBusy = false;

function loadBabies() {
    if (_adminBabiesLoadPromise) return _adminBabiesLoadPromise;
    _adminBabiesLoadPromise = (async () => {
        try {
            const data = await api('/api/babies');
            _adminBabies = Array.isArray(data.babies) ? data.babies : [];
            _adminActiveBabyId = Number(data.active_baby_id) || Number(_adminBabies[0]?.id) || 0;
            if (window.BabySwitcher) {
                BabySwitcher.babies = _adminBabies;
                BabySwitcher.activeBabyId = _adminActiveBabyId;
                window.BabyTheme?.apply(BabySwitcher.activeBaby()?.color);
                BabySwitcher.renderAll();
            }
            renderBabyList();
            renderSyncTargets();
        } catch (error) {
            const container = document.getElementById('baby-list');
            if (container) {
                container.innerHTML = `<p class="baby-empty text-red-400">${esc(error.message || '加载失败')}</p>`;
                container.setAttribute('aria-busy', 'false');
            }
        }
    })().finally(() => {
        _adminBabiesLoadPromise = null;
    });
    return _adminBabiesLoadPromise;
}

function renderBabyList() {
    const container = document.getElementById('baby-list');
    const summary = document.getElementById('baby-list-summary');
    if (!container) return;
    container.setAttribute('aria-busy', 'false');
    if (summary) {
        summary.textContent = _adminBabies.length <= 1
            ? '单宝宝模式，至少保留一个宝宝'
            : `多宝宝模式，共 ${_adminBabies.length} 个`;
    }
    if (_adminBabies.length === 0) {
        container.innerHTML = '<p class="baby-empty">暂无宝宝资料</p>';
        return;
    }
    container.innerHTML = _adminBabies.map(baby => {
        const id = Number(baby.id);
        const active = id === _adminActiveBabyId;
        const birthDate = String(baby.birth_date || '').slice(0, 10);
        const weight = Number(baby.weight);
        const color = window.BabyTheme?.normalize(baby.color) || '#00e5a0';
        const avatarForeground = window.BabyTheme?.foreground(color) || '#081018';
        const meta = [
            birthDate || '未设置出生日期',
            Number.isFinite(weight) ? `${weight.toFixed(1)} kg` : '',
            baby.is_premature ? '早产儿' : '足月儿',
        ].filter(Boolean).join(' · ');
        return `
            <article class="baby-row ${active ? 'is-active' : ''}" role="listitem">
                <span class="baby-row-avatar" style="--baby-row-color:${color};--baby-row-foreground:${avatarForeground}" aria-hidden="true">${esc(String(baby.name || '宝').slice(0, 1))}</span>
                <div class="baby-row-copy">
                    <div class="baby-row-title-line">
                        <span class="baby-row-name">${esc(baby.name || '宝宝')}</span>
                        ${active ? '<span class="baby-active-badge">当前</span>' : ''}
                    </div>
                    <p class="baby-row-meta">${esc(meta)}</p>
                </div>
                <div class="baby-row-actions">
                    ${active ? '' : `<button type="button" class="btn-secondary text-xs" data-activate-baby="${id}">切换</button>`}
                    <button type="button" class="baby-icon-button" data-edit-baby="${id}" title="编辑 ${esc(baby.name || '宝宝')}" aria-label="编辑 ${esc(baby.name || '宝宝')}">
                        <i data-lucide="pencil" aria-hidden="true"></i>
                    </button>
                    <button type="button" class="baby-icon-button is-danger" data-delete-baby="${id}" title="删除 ${esc(baby.name || '宝宝')}" aria-label="删除 ${esc(baby.name || '宝宝')}" ${_adminBabies.length <= 1 ? 'disabled' : ''}>
                        <i data-lucide="trash-2" aria-hidden="true"></i>
                    </button>
                </div>
            </article>
        `;
    }).join('');
    window.lucide?.createIcons();
}

function showBabyModal(babyId = 0) {
    const baby = _adminBabies.find(item => Number(item.id) === Number(babyId));
    const modal = document.getElementById('baby-modal');
    const idInput = document.getElementById('baby-modal-id');
    if (!modal || !idInput) return;
    idInput.value = baby ? String(baby.id) : '';
    document.getElementById('baby-modal-title').textContent = baby ? '编辑宝宝资料' : '添加宝宝';
    document.getElementById('baby-modal-name').value = baby?.name || '';
    document.getElementById('baby-modal-gender').value = baby?.gender || 'male';
    document.getElementById('baby-modal-birth').value = String(baby?.birth_date || getLocalDate()).slice(0, 10);
    document.getElementById('baby-modal-weight').value = baby?.weight || 3.0;
    document.getElementById('baby-modal-premature').checked = Boolean(baby?.is_premature);
    document.getElementById('baby-modal-color').value = window.BabyTheme?.normalize(baby?.color) || '#00e5a0';
    openAppModal(modal, {
        focusSelector: '#baby-modal-name',
        onDismiss: closeBabyModal,
    });
}

function closeBabyModal() {
    closeAppModal(document.getElementById('baby-modal'));
}

async function saveBaby() {
    const id = Number(document.getElementById('baby-modal-id').value) || 0;
    const name = document.getElementById('baby-modal-name').value.trim();
    const birthDate = document.getElementById('baby-modal-birth').value;
    const weight = Number(document.getElementById('baby-modal-weight').value);
    if (!name) {
        showToast('请输入宝宝姓名');
        return;
    }
    if (!birthDate) {
        showToast('请选择出生日期');
        return;
    }
    if (!Number.isFinite(weight) || weight < 0.5 || weight > 10) {
        showToast('体重应在 0.5-10 kg 之间');
        return;
    }
    const data = {
        name,
        gender: document.getElementById('baby-modal-gender').value,
        birth_date: birthDate,
        weight,
        is_premature: document.getElementById('baby-modal-premature').checked ? 1 : 0,
        color: document.getElementById('baby-modal-color').value,
    };
    try {
        await api(id ? `/api/babies/${id}` : '/api/babies', {
            method: id ? 'PATCH' : 'POST',
            body: JSON.stringify(data),
        });
        showToast(id ? '宝宝资料已更新' : '宝宝已添加');
        closeBabyModal();
        await loadBabies();
        await loadSyncSettings();
        focusBabyAction(id ? `[data-edit-baby="${id}"]` : '[data-add-baby]');
    } catch (e) {
        showToast(e.message || '保存失败');
    }
}

async function deleteBaby(id) {
    const baby = _adminBabies.find(item => Number(item.id) === Number(id));
    if (!baby || _adminBabies.length <= 1) return;
    const wasActive = Number(id) === _adminActiveBabyId;
    if (!await showConfirm(`删除 ${baby.name || '宝宝'}？该宝宝的记录、成长、疫苗、随访和倒数日都会永久删除。`, {
        confirmText: '删除宝宝',
        danger: true,
    })) return;
    try {
        const result = await api(`/api/babies/${id}`, { method: 'DELETE' });
        if (window.BabySwitcher) {
            BabySwitcher.activeBabyId = Number(result.active_baby_id) || BabySwitcher.activeBabyId;
            document.documentElement.dataset.activeBabyId = String(BabySwitcher.activeBabyId);
        }
        showToast('宝宝及其关联数据已删除');
        await loadBabies();
        await loadSyncSettings();
        focusBabyAction('[data-add-baby]');
        if (wasActive) {
            document.dispatchEvent(new CustomEvent('baby-tracker:baby-changed', {
                detail: { baby_id: Number(result.active_baby_id) },
            }));
        }
    } catch (e) {
        showToast(e.message || '删除失败');
    }
}

function focusBabyAction(selector) {
    requestAnimationFrame(() => {
        const target = document.querySelector(selector)
            || document.querySelector('[data-add-baby]')
            || document.querySelector('[data-baby-switcher] [data-baby-option][aria-current="true"]');
        target?.focus({ preventScroll: true });
    });
}

function renderSyncTargets() {
    const select = document.getElementById('sync-target-babies');
    if (!select) return;
    const selected = new Set(_syncSettings.target_baby_ids.map(Number));
    const targets = _adminBabies.filter(baby => Number(baby.id) !== _adminActiveBabyId);
    select.replaceChildren(...targets.map(baby => {
        const option = document.createElement('option');
        option.value = String(baby.id);
        option.textContent = String(baby.name || `宝宝 #${baby.id}`);
        option.selected = selected.has(Number(baby.id));
        return option;
    }));
    if (targets.length === 0) {
        const option = document.createElement('option');
        option.value = '';
        option.textContent = '请先添加另一个宝宝';
        option.disabled = true;
        select.append(option);
    }
    window.ThemeControls?.refresh(select);
}

async function loadSyncSettings() {
    try {
        if (_adminBabies.length === 0) await loadBabies();
        applySyncSettings(await api('/api/sync-settings'));
    } catch (error) {
        const status = document.getElementById('sync-settings-status');
        if (status) status.textContent = error.message || '加载同时记录设置失败';
    }
}

function applySyncSettings(settings, { revealEditor = false } = {}) {
    const editor = document.getElementById('sync-settings-editor');
    const editorWasOpen = Boolean(editor && !editor.hidden && editor.open);
    _syncSettings = {
        enabled: Boolean(settings?.enabled),
        sync_edits: Boolean(settings?.sync_edits),
        sync_deletes: Boolean(settings?.sync_deletes),
        record_types: Array.isArray(settings?.record_types) ? settings.record_types.map(String) : [],
        target_baby_ids: Array.isArray(settings?.target_baby_ids)
            ? [...new Set(settings.target_baby_ids
                .map(Number)
                .filter(id => Number.isInteger(id) && id > 0 && id !== _adminActiveBabyId))]
            : [],
    };
    _persistedSyncSettings = {
        enabled: _syncSettings.enabled,
        sync_edits: _syncSettings.sync_edits,
        sync_deletes: _syncSettings.sync_deletes,
        record_types: [..._syncSettings.record_types],
        target_baby_ids: [..._syncSettings.target_baby_ids],
    };
    document.querySelectorAll('#sync-record-types option').forEach(option => {
        option.selected = _syncSettings.record_types.includes(option.value);
    });
    renderSyncTargets();
    updateSyncSettingsUI();
    if (editor) {
        if (!_syncSettings.enabled) {
            editor.open = false;
        } else if (revealEditor || editorWasOpen) {
            editor.open = true;
        }
    }
    window.ThemeControls?.refresh(document.getElementById('sync-record-types'));
    window.ThemeControls?.refresh(document.getElementById('sync-target-babies'));
}

function updateSyncSettingsUI() {
    const multiBaby = _adminBabies.length > 1;
    const toggle = document.getElementById('sync-settings-toggle');
    const editor = document.getElementById('sync-settings-editor');
    const options = document.getElementById('sync-settings-options');
    const status = document.getElementById('sync-settings-status');
    const editorSummary = document.getElementById('sync-settings-editor-summary');
    const editToggle = document.getElementById('sync-edit-toggle');
    const deleteToggle = document.getElementById('sync-delete-toggle');
    const enabled = multiBaby && Boolean(_syncSettings.enabled);
    if (toggle) {
        toggle.setAttribute('aria-checked', String(enabled));
        toggle.disabled = !multiBaby || _syncSettingsBusy;
        toggle.setAttribute('aria-disabled', String(!multiBaby || _syncSettingsBusy));
        toggle.setAttribute('aria-label', enabled ? '暂停一键同时记录' : '开启一键同时记录');
    }
    if (editor) {
        editor.hidden = !enabled;
        if (!enabled) editor.open = false;
    }
    if (options) {
        options.setAttribute('aria-disabled', String(!enabled));
        options.querySelectorAll('select, button').forEach(control => {
            control.disabled = !enabled || _syncSettingsBusy;
        });
    }
    for (const [toggle, checked, label] of [
        [editToggle, _syncSettings.sync_edits, '同步编辑'],
        [deleteToggle, _syncSettings.sync_deletes, '同步删除'],
    ]) {
        if (!toggle) continue;
        const active = enabled && Boolean(checked);
        toggle.setAttribute('aria-checked', String(active));
        toggle.setAttribute('aria-disabled', String(!enabled || _syncSettingsBusy));
        toggle.setAttribute('aria-label', active ? `关闭${label}` : `开启${label}`);
    }
    if (editorSummary) {
        editorSummary.textContent = enabled
            ? `${_syncSettings.record_types.length} 个项目 · ${_syncSettings.target_baby_ids.length} 个目标`
            : '选择记录项目和目标宝宝';
    }
    if (status) {
        if (!multiBaby) {
            status.textContent = '添加第二个宝宝后可配置同时记录';
        } else if (enabled) {
            const count = _syncSettings.target_baby_ids.length;
            const actions = [
                '新增',
                _syncSettings.sync_edits ? '编辑' : '',
                _syncSettings.sync_deletes ? '删除' : '',
            ].filter(Boolean).join('、');
            status.textContent = _persistedSyncSettings.enabled
                ? `已开启，${actions}将同步到 ${count} 个目标宝宝`
                : `待保存，确认联动方式和 ${count} 个目标宝宝后开启`;
        } else {
            status.textContent = '新增记录会同步到目标宝宝，可按需开启编辑和删除联动';
        }
    }
}

function selectedSyncSettings(enabled = _syncSettings.enabled) {
    const recordTypes = Array.from(document.getElementById('sync-record-types')?.selectedOptions || [])
        .map(option => option.value)
        .filter(Boolean);
    const targetBabyIDs = Array.from(document.getElementById('sync-target-babies')?.selectedOptions || [])
        .map(option => Number(option.value))
        .filter(Boolean);
    return {
        enabled: Boolean(enabled),
        sync_edits: Boolean(_syncSettings.sync_edits),
        sync_deletes: Boolean(_syncSettings.sync_deletes),
        record_types: recordTypes,
        target_baby_ids: targetBabyIDs,
    };
}

function toggleSyncEditSetting() {
    if (_syncSettingsBusy || _adminBabies.length <= 1 || !_syncSettings.enabled) return;
    _syncSettings.sync_edits = !_syncSettings.sync_edits;
    updateSyncSettingsUI();
}

function toggleSyncDeleteSetting() {
    if (_syncSettingsBusy || _adminBabies.length <= 1 || !_syncSettings.enabled) return;
    _syncSettings.sync_deletes = !_syncSettings.sync_deletes;
    updateSyncSettingsUI();
}

function focusSyncEditor() {
    requestAnimationFrame(() => {
        const target = document.getElementById('sync-record-types-trigger')
            || document.getElementById('sync-record-types');
        target?.focus({ preventScroll: true });
    });
}

async function toggleSyncSettings() {
    if (_adminBabies.length <= 1 || _syncSettingsBusy) return;
    if (_syncSettings.enabled) {
        if (!_persistedSyncSettings.enabled) {
            _syncSettings = {
                ...selectedSyncSettings(false),
                enabled: false,
            };
            updateSyncSettingsUI();
            return;
        }
        await persistSyncSettings(selectedSyncSettings(false), {
            successMessage: '已暂停同时记录，同步规则已保留',
        });
        return;
    }
    _syncSettings.enabled = true;
    updateSyncSettingsUI();
    document.getElementById('sync-settings-editor')?.setAttribute('open', '');
    focusSyncEditor();
}

async function saveSyncSettings() {
    if (_syncSettingsBusy || _adminBabies.length <= 1) return;
    const settings = selectedSyncSettings(true);
    if (settings.record_types.length === 0 || settings.target_baby_ids.length === 0) {
        showToast('开启同时记录时，请至少选择一个项目和一个目标宝宝', 'warning');
        return;
    }
    await persistSyncSettings(settings, {
        revealEditor: true,
        successMessage: '同时记录设置已保存',
    });
}

async function persistSyncSettings(settings, { revealEditor = false, successMessage = '同时记录设置已保存' } = {}) {
    if (_syncSettingsBusy) return false;
    _syncSettingsBusy = true;
    updateSyncSettingsUI();
    try {
        const saved = await api('/api/sync-settings', {
            method: 'PATCH',
            body: JSON.stringify(settings),
        });
        applySyncSettings(saved, { revealEditor });
        showToast(successMessage);
        return true;
    } catch (error) {
        applySyncSettings(_persistedSyncSettings);
        showToast(error.message || '保存失败');
        return false;
    } finally {
        _syncSettingsBusy = false;
        updateSyncSettingsUI();
    }
}

async function deleteSyncSettings() {
    if (_syncSettingsBusy || _adminBabies.length <= 1) return;
    if (!await showConfirm('删除一键同时记录规则？已选项目和目标宝宝会被清空。', {
        confirmText: '删除规则',
        danger: true,
    })) return;
    const deleted = await persistSyncSettings({
        enabled: false,
        sync_edits: false,
        sync_deletes: false,
        record_types: [],
        target_baby_ids: [],
    }, {
        successMessage: '同步规则已删除',
    });
    if (deleted) {
        requestAnimationFrame(() => {
            document.getElementById('sync-settings-toggle')?.focus({ preventScroll: true });
        });
    }
}

// ── Settings ─────────────────────────────────────────────
async function loadSettings() {
    try {
        const settings = await api('/api/settings');
        if (settings.custom_daily_target) {
            document.getElementById('custom-target').value = settings.custom_daily_target;
        }
        document.getElementById('feeds-per-day').value = settings.feeds_per_day || 8;
        const showLunar = settings.show_lunar === '1' || settings.show_lunar === true;
        window.AppPreferences?.setLunar(showLunar);
    } catch (e) { /* ignore */ }
}

async function saveSettings() {
    const data = {
        feeds_per_day: parseInt(document.getElementById('feeds-per-day').value) || 8,
        custom_daily_target: document.getElementById('custom-target').value || '',
        show_lunar: window.AppPreferences?.showLunar ? '1' : '0',
    };
    try {
        await api('/api/settings', { method: 'PATCH', body: JSON.stringify(data) });
        showToast('设置已保存');
    } catch (e) {
        showToast('保存失败: ' + e.message);
    }
}

// ── Stats ────────────────────────────────────────────────
async function loadStats() {
    try {
        const stats = await api('/api/stats');
        document.getElementById('stat-records').textContent = stats.total_records;
        document.getElementById('stat-feeds').textContent = stats.total_feeds;
        document.getElementById('stat-ml').textContent = stats.total_ml;
        document.getElementById('stat-days').textContent = stats.tracked_days;
    } catch (e) { /* ignore */ }
}

// ── Audit Logs ───────────────────────────────────────────
async function loadLogs() {
    try {
        const logs = apiItems(await api('/api/audit-logs?pageSize=200'));
        renderLogs(logs);
    } catch (e) { /* ignore */ }
}

function renderLogs(logs) {
    const container = document.getElementById('audit-logs');
    if (!logs || logs.length === 0) {
        container.innerHTML = '<p class="text-text-muted text-sm text-center py-4">暂无操作日志</p>';
        return;
    }

    const actionColors = {
        '登录': 'text-accent',
        '登出': 'text-text-muted',
        '注册': 'text-blue-400',
        '快速记录': 'text-accent',
        '创建记录': 'text-accent',
        '编辑记录': 'text-amber-400',
        '删除记录': 'text-red-400',
        '审批用户': 'text-blue-400',
        '修改昵称': 'text-text-secondary',
        '修改宝宝信息': 'text-text-secondary',
        '修改设置': 'text-text-secondary',
        '添加按钮': 'text-accent',
        '修改按钮': 'text-amber-400',
        '删除按钮': 'text-red-400',
        '删除用户': 'text-red-400',
        '重置密码': 'text-amber-400',
        '清除数据': 'text-red-400',
        '导出CSV': 'text-text-secondary',
        'HA快速记录': 'text-emerald-400',
        '生成HA密钥': 'text-emerald-400',
        '备份数据': 'text-blue-400',
        '恢复数据': 'text-amber-400',
        '修改MCP权限': 'text-amber-400',
    };

    container.innerHTML = logs.map(l => {
        const color = actionColors[l.action] || 'text-text-secondary';
        return `
        <div class="flex items-start gap-2 py-1.5 px-2 rounded hover:bg-white/[0.02] transition-colors">
            <span class="font-mono text-[10px] text-text-muted whitespace-nowrap mt-0.5">${l.created_at ? l.created_at.slice(5, 19) : ''}</span>
            <span class="text-xs ${color} font-medium whitespace-nowrap">${esc(l.action)}</span>
            <span class="text-xs text-text-muted truncate">${esc(l.username)}${l.detail ? ' · ' + esc(l.detail) : ''}</span>
        </div>`;
    }).join('');
}

function exportCSV() {
    window.location.href = appUrl('/api/export/csv');
}

// ── Backup & Restore ─────────────────────────────────────
function backupExport() {
    window.location.href = appUrl('/api/backup/export');
}

function showRestoreModal() {
    const m = document.getElementById('restore-modal');
    document.getElementById('restore-file').value = '';
    openAppModal(m, {
        focusSelector: '#restore-file-trigger, #restore-file',
        onDismiss: closeRestoreModal,
    });
}

function closeRestoreModal() {
    const m = document.getElementById('restore-modal');
    closeAppModal(m);
}

async function backupRestore() {
    const fileInput = document.getElementById('restore-file');
    if (!fileInput.files || !fileInput.files[0]) {
        showToast('请选择备份文件');
        return;
    }
    if (!await showConfirm('确定恢复备份？当前所有数据将被覆盖，此操作不可撤销！', { confirmText: '恢复', danger: true })) return;

    const formData = new FormData();
    formData.append('file', fileInput.files[0]);

    try {
        const res = await fetch(appUrl('/api/backup/restore'), {
            method: 'POST',
            body: formData,
            headers: { 'Authorization': `Bearer ${localStorage.getItem('token')}` }
        });
        const data = await res.json();
        if (!res.ok) throw new Error(data.error || '恢复失败');
        const counts = data.counts || {};
        const summary = Object.entries(counts).map(([t, c]) => `${t}: ${c}条`).join(', ');
        showToast(`备份已恢复 — ${summary}`);
        closeRestoreModal();
        loadStats();
        loadUsers();
        loadButtons();
        loadLogs();
    } catch (e) {
        showToast(e.message);
    }
}

async function clearData() {
    if (!await showConfirm('确定清除所有记录？此操作不可恢复！', { confirmText: '继续', danger: true })) return;
    if (!await showConfirm('再次确认：清除所有喂养、排泄、症状记录？', { confirmText: '确认清除', danger: true })) return;
    try {
        await api('/api/data/clear', { method: 'POST' });
        showToast('所有记录已清除');
        loadStats();
    } catch (e) {
        showToast('操作失败: ' + e.message);
    }
}

// ── Reset Password ──────────────────────────────────────
let _resetUserId = null;
let _resetUserName = '';

function showResetPasswordModal(userId, userName) {
    _resetUserId = userId;
    _resetUserName = userName;
    let modal = document.getElementById('reset-pw-modal');
    if (!modal) {
        modal = document.createElement('div');
        modal.id = 'reset-pw-modal';
        modal.className = 'app-modal hidden items-center justify-center';
        modal.setAttribute('role', 'dialog');
        modal.setAttribute('aria-modal', 'true');
        modal.setAttribute('aria-labelledby', 'reset-pw-modal-title');
        document.body.appendChild(modal);
    }
    modal.innerHTML = `
    <div class="app-modal-panel">
        <h3 id="reset-pw-modal-title" class="app-modal-title mb-4">修改密码 - ${esc(userName)}</h3>
        <div class="space-y-3">
            <div>
                <label class="field-label" for="reset-pw-input">新密码</label>
                <input type="password" id="reset-pw-input" class="input-field font-mono" placeholder="输入新密码（6-128位）" autocomplete="new-password" minlength="6" maxlength="128">
            </div>
            <div>
                <label class="field-label" for="reset-pw-confirm">确认密码</label>
                <input type="password" id="reset-pw-confirm" class="input-field font-mono" placeholder="再次输入新密码" autocomplete="new-password" minlength="6" maxlength="128">
            </div>
        </div>
        <div class="modal-actions">
            <button type="button" class="btn-secondary text-sm" onclick="closeResetPasswordModal()">取消</button>
            <button type="button" class="btn-primary text-sm" onclick="resetPassword()">确认</button>
        </div>
    </div>`;
    openAppModal(modal, {
        focusSelector: '#reset-pw-input',
        onDismiss: closeResetPasswordModal,
    });
}

function closeResetPasswordModal() {
    const modal = document.getElementById('reset-pw-modal');
    closeAppModal(modal);
    _resetUserId = null;
}

async function resetPassword() {
    const pw = document.getElementById('reset-pw-input').value;
    const confirmation = document.getElementById('reset-pw-confirm').value;
    if (pw.length < 6 || pw.length > 128) {
        showToast('密码长度应为 6-128 位');
        return;
    }
    if (pw !== confirmation) {
        showToast('两次输入的密码不一致');
        return;
    }
    try {
        await api(`/api/users/${_resetUserId}`, {
            method: 'PATCH',
            body: JSON.stringify({ password: pw })
        });
        showToast('密码已重置');
        closeResetPasswordModal();
    } catch (e) {
        showToast(e.message);
    }
}

// ── Rename User ─────────────────────────────────────────
let _renameUserId = null;

function showRenameUserModal(userId, currentName) {
    _renameUserId = userId;
    let modal = document.getElementById('rename-user-modal');
    if (!modal) {
        modal = document.createElement('div');
        modal.id = 'rename-user-modal';
        modal.className = 'app-modal hidden items-center justify-center';
        modal.setAttribute('role', 'dialog');
        modal.setAttribute('aria-modal', 'true');
        modal.setAttribute('aria-labelledby', 'rename-user-modal-title');
        document.body.appendChild(modal);
    }
    modal.innerHTML = `
    <div class="app-modal-panel">
        <h3 id="rename-user-modal-title" class="app-modal-title mb-4">修改登录名</h3>
        <div>
            <label class="field-label" for="rename-user-input">新登录名</label>
            <input type="text" id="rename-user-input" class="input-field font-mono" placeholder="输入新登录名（至少2位）" value="${esc(currentName)}">
            <p class="page-meta text-text-muted mt-1">当前：${esc(currentName)}</p>
        </div>
        <div class="modal-actions">
            <button type="button" class="btn-secondary text-sm" onclick="closeRenameUserModal()">取消</button>
            <button type="button" class="btn-primary text-sm" onclick="renameUser()">确认</button>
        </div>
    </div>`;
    openAppModal(modal, {
        focusSelector: '#rename-user-input',
        onDismiss: closeRenameUserModal,
    });
    requestAnimationFrame(() => document.getElementById('rename-user-input')?.select());
}

function closeRenameUserModal() {
    const modal = document.getElementById('rename-user-modal');
    closeAppModal(modal);
    _renameUserId = null;
}

async function renameUser() {
    const newName = document.getElementById('rename-user-input').value.trim();
    if (!newName || newName.length < 2) {
        showToast('用户名至少2个字符');
        return;
    }
    const renamedUserId = _renameUserId;
    try {
        const result = await api(`/api/users/${renamedUserId}`, {
            method: 'PATCH',
            body: JSON.stringify({ username: newName })
        });
        const currentAdminButton = document.querySelector('[data-change-admin-pw]');
        if (currentAdminButton && Number(currentAdminButton.dataset.adminId) === renamedUserId) {
            const currentAdminName = document.getElementById('admin-account-name');
            if (currentAdminName) currentAdminName.textContent = result.username || newName;
            currentAdminButton.dataset.adminName = result.username || newName;
        }
        showToast('用户名已更新');
        closeRenameUserModal();
        loadUsers();
    } catch (e) {
        showToast(e.message);
    }
}

// ── HA Integration Wizard ────────────────────────────────
let _haButtons = [];

async function loadHaApiKey() {
    try {
        const data = await api('/api/ha/api-key');
        const el = document.getElementById('ha-api-key');
        if (el) el.value = data.api_key || '';
    } catch (e) { /* ignore */ }
    loadHaButtons();
}

async function loadHaButtons() {
    try {
        _haButtons = await api('/api/ha/buttons');
        renderHaButtonChecks();
    } catch (e) {
        _haButtons = [];
    }
}

function renderHaButtonChecks() {
    const container = document.getElementById('ha-button-checks');
    if (!container) return;
    if (_haButtons.length === 0) {
        container.innerHTML = '<p class="text-[10px] text-text-muted">暂无启用的快速记录按钮</p>';
        return;
    }
    const typeLabels = { feed: '喂养', excrete: '排泄', symptom: '症状', supplement: '补充' };
    const typeColors = { feed: 'text-blue-400', excrete: 'text-amber-400', symptom: 'text-red-400', supplement: 'text-emerald-400' };
    container.innerHTML = _haButtons.map(b => `
        <label class="flex items-center gap-2 py-1 cursor-pointer">
            <input type="checkbox" class="ha-entity accent-accent" data-type="switch" data-id="${b.id}" data-label="${esc(b.label)}" checked>
            <span class="text-xs ${typeColors[b.type] || ''}">${typeLabels[b.type] || b.type}</span>
            <span class="text-xs text-text-primary">${esc(b.label)}</span>
        </label>
    `).join('');
}

function haToggleAllButtons() {
    const checks = document.querySelectorAll('.ha-entity[data-type="switch"]');
    const allChecked = Array.from(checks).every(c => c.checked);
    checks.forEach(c => { c.checked = !allChecked; });
}

let _currentMcpPermission = 'basic';
let _mcpPermissionBusy = false;

const MCP_PERMISSION_COPY = {
    basic: '只读最近 30 天的记录、成长数据和宝宝资料',
    advanced: '可读取最近 30 天数据，并新增日常、成长、疫苗和健康随访记录',
    full: '可访问全部历史数据，并修改宝宝资料、业务配置和管理数据',
};

const MCP_PERMISSION_LABELS = {
    basic: '基础',
    advanced: '进阶',
    full: '完全',
};

function updateMcpPermissionUI(config) {
    const requested = config?.permission_level;
    if (Object.prototype.hasOwnProperty.call(MCP_PERMISSION_LABELS, requested)) {
        _currentMcpPermission = requested;
    }
    document.querySelectorAll('[data-mcp-permission]').forEach(input => {
        input.checked = input.value === _currentMcpPermission;
        input.disabled = _mcpPermissionBusy;
    });
    const summary = document.getElementById('mcp-permission-summary');
    if (summary) summary.textContent = MCP_PERMISSION_COPY[_currentMcpPermission] || MCP_PERMISSION_COPY.basic;
    const pill = document.getElementById('mcp-permission-level-pill');
    if (pill) {
        pill.textContent = MCP_PERMISSION_LABELS[_currentMcpPermission] || MCP_PERMISSION_LABELS.basic;
        pill.classList.toggle('is-warning', _currentMcpPermission === 'full');
    }
    const warning = document.getElementById('mcp-full-permission-warning');
    if (warning) warning.hidden = _currentMcpPermission !== 'full';
}

function setMcpPermissionBusy(busy) {
    _mcpPermissionBusy = busy;
    document.querySelectorAll('[data-mcp-permission]').forEach(input => {
        input.disabled = busy;
    });
}

async function requestMcpPermissionChange(level) {
    if (_mcpPermissionBusy || !Object.prototype.hasOwnProperty.call(MCP_PERMISSION_LABELS, level)) return;
    if (level === _currentMcpPermission) return;
    if (level === 'full' && _currentMcpPermission !== 'full') {
        updateMcpPermissionUI({ permission_level: _currentMcpPermission });
        const modal = document.getElementById('mcp-full-access-modal');
        openAppModal(modal, {
            focusSelector: '#mcp-full-access-modal .btn-secondary',
            onDismiss: closeMcpFullAccessModal,
        });
        return;
    }
    await saveMcpPermission(level, false);
}

async function saveMcpPermission(level, acknowledgeFullAccess) {
    if (_mcpPermissionBusy) return;
    setMcpPermissionBusy(true);
    try {
        const result = await api('/api/mcp/config', {
            method: 'PATCH',
            body: JSON.stringify({
                permission_level: level,
                acknowledge_full_access: acknowledgeFullAccess,
            }),
        });
        updateMcpServiceStatus(result);
        showToast(result.message || `MCP 权限已设为${MCP_PERMISSION_LABELS[level]}`);
    } catch (e) {
        updateMcpPermissionUI({ permission_level: _currentMcpPermission });
        showToast(e.message);
    } finally {
        setMcpPermissionBusy(false);
    }
}

function closeMcpFullAccessModal() {
    const modal = document.getElementById('mcp-full-access-modal');
    closeAppModal(modal);
    updateMcpPermissionUI({ permission_level: _currentMcpPermission });
}

async function backupAndEnableMcpFull() {
    backupExport();
    closeMcpFullAccessModal();
    await saveMcpPermission('full', true);
}

async function confirmMcpFullAccess() {
    closeMcpFullAccessModal();
    await saveMcpPermission('full', true);
}

function updateMcpServiceStatus(config) {
    const enabled = config?.mcp_enabled ?? config?.enabled ?? false;
    const available = config?.mcp_available ?? config?.available ?? enabled;
    const permissionLabel = config?.permission_label || MCP_PERMISSION_LABELS[config?.permission_level] || '基础';
    const state = document.getElementById('mcp-service-state');
    const status = document.getElementById('mcp-service-status');
    const endpoint = document.getElementById('mcp-endpoint');
    const toggle = document.getElementById('mcp-service-toggle');

    if (state) {
        state.textContent = available ? '已启用' : '未启用';
        state.classList.toggle('is-enabled', available);
        state.classList.remove('is-pending');
        state.classList.toggle('is-disabled', !enabled);
        state.dataset.state = available ? 'enabled' : 'disabled';
    }
    if (status) {
        status.textContent = available
            ? `MCP 已启用，当前为${permissionLabel}权限`
            : '默认关闭，可由管理员独立启用';
    }
    if (endpoint) {
        endpoint.value = available ? new URL(appUrl('/mcp'), location.origin).toString() : '';
        endpoint.placeholder = enabled ? '正在生成端点' : '启用后生成';
    }
    if (toggle) {
        toggle.setAttribute('aria-checked', String(enabled));
        toggle.setAttribute('aria-label', enabled ? '关闭 MCP 服务' : '启用 MCP 服务');
        toggle.title = enabled ? '关闭 MCP 服务' : '启用 MCP 服务';
        toggle.dataset.ready = 'true';
        toggle.disabled = toggle.dataset.busy === 'true';
    }
    updateMcpPermissionUI(config);
    setMcpSettingsExpanded(enabled);
}

function setMcpSettingsExpanded(expanded) {
    const details = document.getElementById('mcp-settings-details');
    if (!details) return;
    details.classList.toggle('is-open', expanded);
    details.setAttribute('aria-hidden', String(!expanded));
    details.inert = !expanded;
}

function setMcpSwitchBusy(busy) {
    const toggle = document.getElementById('mcp-service-toggle');
    if (!toggle) return;
    toggle.dataset.busy = String(busy);
    toggle.setAttribute('aria-busy', String(busy));
    toggle.disabled = busy || toggle.dataset.ready !== 'true';
}

async function toggleMcpService() {
    const toggle = document.getElementById('mcp-service-toggle');
    if (!toggle || toggle.dataset.ready !== 'true' || toggle.dataset.busy === 'true') return;
    const enabled = toggle.getAttribute('aria-checked') !== 'true';
    setMcpSwitchBusy(true);
    try {
        const result = await api('/api/mcp/config', {
            method: 'PATCH',
            body: JSON.stringify({ enabled }),
        });
        updateMcpServiceStatus(result);
        showToast(result.message || (enabled ? 'MCP 服务已开启' : 'MCP 服务已关闭'));
    } catch (e) {
        showToast(e.message);
    } finally {
        setMcpSwitchBusy(false);
    }
}

async function loadMcpConfig() {
    try {
        const config = await api('/api/mcp/config');
        updateMcpServiceStatus(config);
    } catch (e) {
        console.warn('加载 MCP 配置失败', e);
    }
}

async function generateHaApiKey() {

    if (!await showConfirm('生成新的 API 密钥？旧密钥将立即失效。', { confirmText: '生成' })) return;
    try {
        const data = await api('/api/ha/api-key', { method: 'POST' });
        const el = document.getElementById('ha-api-key');
        if (el) el.value = data.api_key || '';
        showToast('API 密钥已生成');
    } catch (e) {
        showToast(e.message);
    }
}

function copyHaApiKey() {
    const el = document.getElementById('ha-api-key');
    if (!el || !el.value) {
        showToast('请先生成 API 密钥');
        return;
    }
    _copyText(el.value, '密钥已复制');
}

async function loadMcpApiKey() {
    try {
        const data = await api('/api/mcp/api-key');
        const el = document.getElementById('mcp-api-key');
        if (el) el.value = data.api_key || '';
    } catch (e) {
        console.warn('加载 MCP API 密钥失败', e);
    }
}

async function generateMcpApiKey() {
    if (!await showConfirm('生成新的 MCP API 密钥？旧密钥将立即失效。', { confirmText: '生成' })) return;
    try {
        const data = await api('/api/mcp/api-key', { method: 'POST' });
        const el = document.getElementById('mcp-api-key');
        if (el) el.value = data.api_key || '';
        showToast('MCP API 密钥已生成');
    } catch (e) {
        showToast(e.message);
    }
}

function copyMcpApiKey() {
    const el = document.getElementById('mcp-api-key');
    if (!el || !el.value) {
        showToast('请先生成 MCP API 密钥');
        return;
    }
    _copyText(el.value, 'MCP API 密钥已复制');
}

function generateHaYaml() {
    const host = document.getElementById('ha-host')?.value?.trim() || '<BABY_TRACKER_IP>';
    const port = document.getElementById('ha-port')?.value || '8964';
    const apiKey = document.getElementById('ha-api-key')?.value || '<YOUR_API_KEY>';
    const base = `http://${host}:${port}`;
    const babyID = Number(BabySwitcher?.activeBabyId)
        || Number(document.documentElement.dataset.activeBabyId)
        || 0;
    const haResource = path => `${base}/${path}${babyID > 0 ? `?baby_id=${babyID}` : ''}`;

    const sensors = [];
    const switches = [];

    document.querySelectorAll('.ha-entity').forEach(cb => {
        if (!cb.checked) return;
        const type = cb.dataset.type;
        const id = cb.dataset.id;
        if (type === 'sensor') sensors.push(id);
        else if (type === 'switch') switches.push({ id: parseInt(id), label: cb.dataset.label });
    });

    if (sensors.length === 0 && switches.length === 0) {
        document.getElementById('ha-yaml-output').textContent = '# 请至少勾选一个传感器或开关';
        return;
    }

    const lines = [];

    if (sensors.length > 0) {
        lines.push('sensor:');
        const sensorConfigs = {
            'status': {
                name: '宝宝今日奶量',
                resource: 'api/ha/status',
                value_template: '{{ value_json.state }}',
                unit: 'ml',
                attributes_path: '$.attributes',
                attrs: ['total_feed_ml', 'feed_count', 'target_ml', 'remaining_ml', 'feed_progress', 'progress_percent', 'urine_count', 'stool_count', 'last_feed_time', 'estimated_feeds_left', 'per_feed_ml']
            },
            'feed-today': {
                name: '宝宝今日喂养',
                resource: 'api/ha/feed-today',
                value_template: '{{ value_json.state }}',
                unit: '',
                attributes_path: '$.attributes',
                attrs: ['feed_count', 'feeds']
            },
            'last-feed': {
                name: '宝宝上次喂养',
                resource: 'api/ha/last-feed',
                value_template: '{{ value_json.state }}',
                unit: '',
                attributes_path: '$.attributes',
                attrs: ['sub_type', 'amount_ml', 'duration_min']
            },
            'excrete-today': {
                name: '宝宝今日排泄',
                resource: 'api/ha/excrete-today',
                value_template: '{{ value_json.state }}',
                unit: '',
                attributes_path: '$.attributes',
                attrs: ['urine_count', 'stool_count', 'total_count']
            }
        };

        sensors.forEach(sid => {
            const cfg = sensorConfigs[sid];
            if (!cfg) return;
            lines.push(`  - platform: rest`);
            lines.push(`    name: "${cfg.name}"`);
            lines.push(`    resource: "${haResource(cfg.resource)}"`);
            lines.push(`    value_template: "${cfg.value_template}"`);
            if (cfg.unit) lines.push(`    unit_of_measurement: "${cfg.unit}"`);
            if (cfg.attrs.length > 0) {
                if (cfg.attributes_path) lines.push(`    json_attributes_path: "${cfg.attributes_path}"`);
                lines.push(`    json_attributes:`);
                cfg.attrs.forEach(a => lines.push(`      - ${a}`));
            }
            lines.push(`    headers:`);
            lines.push(`      Authorization: "Bearer ${apiKey}"`);
            lines.push(`    scan_interval: 300`);
            lines.push('');
        });
    }

    if (switches.length > 0) {
        lines.push('switch:');
        switches.forEach(sw => {
            const safeName = sw.label.replace(/[^a-zA-Z0-9\u4e00-\u9fff]/g, '_');
            lines.push(`  # ${sw.label}`);
            lines.push(`  - platform: rest`);
            lines.push(`    name: "${sw.label}"`);
            lines.push(`    resource: "${haResource(`api/ha/button/${sw.id}`)}"`);
            lines.push(`    body_on: '{"state":"on"}'`);
            lines.push(`    body_off: '{"state":"off"}'`);
            lines.push(`    is_on_template: "{{ value_json.state == 'on' }}"`);
            lines.push(`    headers:`);
            lines.push(`      Authorization: "Bearer ${apiKey}"`);
            lines.push(`      Content-Type: application/json`);
            lines.push(`    scan_interval: 5`);
            lines.push('');
        });
    }

    document.getElementById('ha-yaml-output').textContent = lines.join('\n').trimEnd();
}

function copyHaYaml() {
    const text = document.getElementById('ha-yaml-output')?.textContent;
    if (!text || text.trim() === '' || text.includes('点击上方按钮')) {
        showToast('请先点击生成配置代码');
        return;
    }
    _copyText(text, '配置已复制到剪贴板');
}

function _copyText(text, msg) {
    if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(() => {
            showToast(msg || '已复制');
        }).catch(() => {
            _fallbackCopy(text, msg);
        });
    } else {
        _fallbackCopy(text, msg);
    }
}

function _fallbackCopy(text, msg) {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.cssText = 'position:fixed;left:-9999px;top:-9999px;opacity:0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    try {
        document.execCommand('copy');
        showToast(msg || '已复制');
    } catch (e) {
        showToast('复制失败，请手动选择文本复制');
    }
    document.body.removeChild(ta);
}
