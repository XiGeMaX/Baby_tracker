const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const source = fs.readFileSync(
    path.resolve(__dirname, '../../static/sw.js'),
    'utf8',
);

function loadWorker({ fetchImpl = () => Promise.reject(new TypeError('offline')) } = {}) {
    const listeners = new Map();
    const deletedCaches = [];
    const scope = 'https://example.test/baby/';
    const self = {
        registration: { scope },
        location: new URL(scope),
        addEventListener(type, listener) {
            listeners.set(type, listener);
        },
        skipWaiting() {},
        clients: { claim() {} },
    };
    const caches = {
        keys: async () => [
            'baby-tracker-v48',
            'baby-tracker-v49',
            'baby-tracker-v50',
            'unrelated-app-v12',
        ],
        delete: async key => {
            deletedCaches.push(key);
            return true;
        },
    };

    vm.runInNewContext(source, {
        URL,
        Response,
        self,
        caches,
        fetch: fetchImpl,
    });
    return { listeners, deletedCaches };
}

test('offline API failures return a non-success response and structured error', async () => {
    const { listeners } = loadWorker();
    let responsePromise;
    listeners.get('fetch')({
        request: {
            url: 'https://example.test/baby/api/records',
            method: 'POST',
        },
        respondWith(promise) {
            responsePromise = promise;
        },
    });

    const response = await responsePromise;
    assert.equal(response.status, 503);
    assert.equal(response.headers.get('content-type'), 'application/json; charset=utf-8');
    assert.equal(response.headers.get('cache-control'), 'no-store');
    assert.deepEqual(await response.json(), {
        error: {
            code: 'SERVICE_UNAVAILABLE',
            message: '当前处于离线状态，请联网后重试',
        },
    });
});

test('activation only removes old Baby Tracker caches', async () => {
    const { listeners, deletedCaches } = loadWorker();
    let activationPromise;
    listeners.get('activate')({
        waitUntil(promise) {
            activationPromise = promise;
        },
    });

    await activationPromise;
    assert.deepEqual(deletedCaches, ['baby-tracker-v48', 'baby-tracker-v49']);
});
