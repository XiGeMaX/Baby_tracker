(function (root, factory) {
    const calendarData = factory();
    if (typeof module === 'object' && module.exports) {
        module.exports = calendarData;
    } else {
        root.GrowthCalendarData = calendarData;
    }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
    const DEFAULT_PAGE_SIZE = 200;

    function abortError() {
        const error = new Error('请求已取消');
        error.name = 'AbortError';
        return error;
    }

    function withQueryParams(url, params) {
        const query = Object.entries(params)
            .filter(([, value]) => value !== undefined && value !== null && value !== '')
            .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(String(value))}`)
            .join('&');
        if (!query) return url;
        return `${url}${url.includes('?') ? '&' : '?'}${query}`;
    }

    async function fetchAllPages(
        fetchPage,
        {
            signal = null,
            isCurrent = () => true,
            selectItems = payload => Array.isArray(payload) ? payload : payload?.data || [],
        } = {},
    ) {
        if (signal?.aborted) throw abortError();

        const items = [];
        let page = 1;
        let totalPages = 1;

        do {
            if (signal?.aborted || !isCurrent()) return null;
            const payload = await fetchPage(page, signal);
            if (signal?.aborted || !isCurrent()) return null;
            items.push(...selectItems(payload));
            totalPages = Math.max(1, Number(payload?.pagination?.totalPages) || 1);
            page++;
        } while (page <= totalPages);

        return items;
    }

    function calendarSnapshotKey(babyId, year) {
        const normalizedBabyId = Number(babyId);
        const normalizedYear = Number(year);
        if (!Number.isInteger(normalizedBabyId)
            || !Number.isInteger(normalizedYear)
            || normalizedYear < 1
            || normalizedYear > 9999) {
            return '';
        }
        return `${normalizedBabyId}:${normalizedYear}`;
    }

    function normalizeCalendarSnapshot(payload) {
        const asArray = value => Array.isArray(value) ? value : [];
        const vaccines = payload?.vaccines || {};
        const health = payload?.health || {};
        const countdownList = asArray(payload?.countdowns);
        const countdownDates = new Map();
        countdownList.forEach(item => {
            if (!countdownDates.has(item.target_date)) {
                countdownDates.set(item.target_date, []);
            }
            countdownDates.get(item.target_date).push(item);
        });

        return {
            year: Number(payload?.year) || 0,
            recordDates: new Set(asArray(payload?.records)),
            vaccineVaccinatedDates: new Set(asArray(vaccines.vaccinated)),
            vaccineOverdueDates: new Set(asArray(vaccines.overdue)),
            vaccineUpcomingDates: new Set(asArray(vaccines.upcoming)),
            healthCompletedDates: new Set(asArray(health.completed)),
            healthPlannedDates: new Set([
                ...asArray(health.upcoming),
                ...asArray(health.overdue),
            ]),
            countdownDates,
            countdownList,
        };
    }

    function createClient({ api, apiItems }) {
        if (typeof api !== 'function' || typeof apiItems !== 'function') {
            throw new TypeError('GrowthCalendarData client requires api and apiItems functions');
        }
        const snapshotCache = new Map();

        async function fetchCollection(path, babyId, options = {}) {
            const { signal = null, isCurrent = () => true, pageSize = DEFAULT_PAGE_SIZE } = options;
            return fetchAllPages(
                (page, pageSignal) => api(
                    withQueryParams(path, {
                        page,
                        pageSize,
                        baby_id: babyId,
                    }),
                    { signal: pageSignal },
                ),
                {
                    signal,
                    isCurrent,
                    selectItems: apiItems,
                },
            );
        }

        async function fetchCountdownData(babyId, options = {}) {
            return fetchCollection('/api/countdowns', babyId, options);
        }

        async function fetchSnapshot(babyId, options = {}) {
            const { year, signal = null, isCurrent = () => true } = options;
            const normalizedYear = Number(year);
            if (!Number.isInteger(normalizedYear) || normalizedYear < 1 || normalizedYear > 9999) {
                throw new RangeError('year must be an integer between 1 and 9999');
            }
            if (signal?.aborted || !isCurrent()) return null;

            const payload = await api(
                withQueryParams('/api/growth-calendar/dates', {
                    baby_id: babyId,
                    year: normalizedYear,
                }),
                { signal },
            );
            if (signal?.aborted || !isCurrent()) {
                return null;
            }
            return normalizeCalendarSnapshot(payload);
        }

        async function loadSnapshot(babyId, options = {}) {
            const {
                year,
                force = false,
                signal = null,
                isCurrent = () => true,
            } = options;
            const key = calendarSnapshotKey(babyId, year);
            if (!key) {
                throw new RangeError('year must be an integer between 1 and 9999');
            }
            if (signal?.aborted || !isCurrent()) return null;

            if (!force && snapshotCache.has(key)) {
                return snapshotCache.get(key);
            }

            const snapshot = await fetchSnapshot(babyId, { year, signal, isCurrent });
            if (snapshot && !signal?.aborted && isCurrent()) {
                snapshotCache.set(key, snapshot);
            }
            return snapshot;
        }

        function peekSnapshot(babyId, year) {
            const key = calendarSnapshotKey(babyId, year);
            return key ? snapshotCache.get(key) || null : null;
        }

        function clearSnapshotCache(babyId = null) {
            if (babyId === null) {
                snapshotCache.clear();
                return;
            }
            const prefix = `${Number(babyId)}:`;
            for (const key of snapshotCache.keys()) {
                if (key.startsWith(prefix)) snapshotCache.delete(key);
            }
        }

        return {
            fetchCountdownData,
            fetchSnapshot,
            loadSnapshot,
            peekSnapshot,
            clearSnapshotCache,
        };
    }

    return {
        createClient,
        fetchAllPages,
        withQueryParams,
    };
});
