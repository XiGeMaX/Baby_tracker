const assert = require('node:assert/strict');
const test = require('node:test');

const { createClient } = require('../../static/js/growth-calendar-data.js');

function apiItems(payload) {
    if (Array.isArray(payload)) return payload;
    if (Array.isArray(payload?.data)) return payload.data;
    return [];
}

function calendarPayload(year) {
    return {
        year,
        records: [`${year}-01-02`, `${year}-12-31`],
        vaccines: {
            vaccinated: [`${year}-03-04`],
            overdue: [`${year}-05-06`],
            upcoming: [`${year}-07-08`],
        },
        health: {
            completed: [`${year}-09-10`],
            upcoming: [`${year}-11-12`],
            overdue: [`${year}-02-03`],
        },
        countdowns: [{
            id: year,
            title: '复诊',
            target_date: `${year}-12-24`,
        }],
    };
}

function createCalendarApi(requests, options = {}) {
    return async (url, fetchOptions = {}) => {
        requests.push({ url, signal: fetchOptions.signal });
        const parsed = new URL(url, 'http://localhost');
        const year = Number(parsed.searchParams.get('year'));

        if (parsed.pathname === '/api/growth-calendar/dates') {
            if (options.beforeResponse) await options.beforeResponse(parsed, year);
            if (options.failYear === year) throw new Error(`${year} unavailable`);
            return calendarPayload(year);
        }
        if (parsed.pathname === '/api/countdowns') {
            const page = Number(parsed.searchParams.get('page')) || 1;
            const pageSize = Number(parsed.searchParams.get('pageSize')) || 200;
            const items = options.countdowns || [];
            const start = (page - 1) * pageSize;
            return {
                data: items.slice(start, start + pageSize),
                pagination: {
                    page,
                    pageSize,
                    totalItems: items.length,
                    totalPages: Math.ceil(items.length / pageSize),
                },
            };
        }
        throw new Error(`unexpected request: ${url}`);
    };
}

test('loadSnapshot requests one year at a time and caches each baby year', async () => {
    const requests = [];
    const client = createClient({
        api: createCalendarApi(requests),
        apiItems,
    });

    const first = await client.loadSnapshot(17, { year: 2026 });

    assert.equal(requests.length, 1);
    assert.equal(new URL(requests[0].url, 'http://localhost').pathname, '/api/growth-calendar/dates');
    assert.equal(new URL(requests[0].url, 'http://localhost').searchParams.get('baby_id'), '17');
    assert.equal(new URL(requests[0].url, 'http://localhost').searchParams.get('year'), '2026');
    assert.deepEqual([...first.recordDates], ['2026-01-02', '2026-12-31']);
    assert.equal(first.vaccineVaccinatedDates.has('2026-03-04'), true);
    assert.equal(first.vaccineOverdueDates.has('2026-05-06'), true);
    assert.equal(first.vaccineUpcomingDates.has('2026-07-08'), true);
    assert.equal(first.healthCompletedDates.has('2026-09-10'), true);
    assert.equal(first.healthPlannedDates.has('2026-11-12'), true);
    assert.equal(first.healthPlannedDates.has('2026-02-03'), true);
    assert.equal(first.countdownDates.get('2026-12-24')[0].title, '复诊');

    const cached = await client.loadSnapshot(17, { year: 2026 });
    assert.equal(cached, first);
    assert.equal(requests.length, 1);

    const secondYear = await client.loadSnapshot(17, { year: 2027 });
    assert.notEqual(secondYear, first);
    assert.equal(secondYear.recordDates.has('2027-01-02'), true);
    assert.equal(requests.length, 2);

    client.clearSnapshotCache();
    await client.loadSnapshot(17, { year: 2026 });
    assert.equal(requests.length, 3);
    requests.forEach(request => {
        assert.equal(new URL(request.url, 'http://localhost').searchParams.get('baby_id'), '17');
    });
});

test('fetchCountdownData reads every countdown page with the captured baby scope', async () => {
    const requests = [];
    const countdowns = Array.from({ length: 205 }, (_, index) => ({
        id: index + 1,
        title: `倒数日 ${index + 1}`,
        target_date: '2026-12-24',
    }));
    const client = createClient({
        api: createCalendarApi(requests, { countdowns }),
        apiItems,
    });

    const items = await client.fetchCountdownData(17);

    assert.equal(items.length, 205);
    assert.equal(items[0].id, 1);
    assert.equal(items.at(-1).id, 205);
    assert.equal(requests.length, 2);
    requests.forEach(request => {
        const parsed = new URL(request.url, 'http://localhost');
        assert.equal(parsed.searchParams.get('baby_id'), '17');
        assert.equal(parsed.searchParams.get('year'), null);
    });
});

test('loadSnapshot rejects a failed year without caching partial data', async () => {
    const requests = [];
    const client = createClient({
        api: createCalendarApi(requests, { failYear: 2026 }),
        apiItems,
    });

    await assert.rejects(() => client.loadSnapshot(17, { year: 2026 }), /2026 unavailable/);
    assert.equal(client.peekSnapshot(17, 2026), null);
    assert.equal(requests.length, 1);
});

test('loadSnapshot does not cache a stale response', async () => {
    const requests = [];
    let current = true;
    let invalidateResponse = true;
    const client = createClient({
        api: createCalendarApi(requests, {
            beforeResponse: () => {
                if (invalidateResponse) {
                    current = false;
                    invalidateResponse = false;
                }
            },
        }),
        apiItems,
    });

    const stale = await client.loadSnapshot(17, {
        year: 2026,
        isCurrent: () => current,
    });

    assert.equal(stale, null);
    assert.equal(client.peekSnapshot(17, 2026), null);
    assert.equal(requests.length, 1);

    current = true;
    const fresh = await client.loadSnapshot(17, {
        year: 2026,
        isCurrent: () => current,
    });
    assert.notEqual(fresh, null);
    assert.equal(requests.length, 2);
});
