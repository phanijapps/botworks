import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { isConnectorOperatorOrigin } from '../../src/shared/api/connector-origin.ts';

test('connector operator authority is limited to loopback origins', () => {
  for (const origin of ['http://localhost:8787', 'https://127.0.0.1', 'http://127.0.3.7:9245', 'http://[::1]:8787']) {
    assert.equal(isConnectorOperatorOrigin(origin), true, origin);
  }
  for (const origin of ['', 'file:///settings', 'http://192.168.1.5:9245', 'https://localhost.example.test', 'http://127.0.0.1.example.test']) {
    assert.equal(isConnectorOperatorOrigin(origin), false, origin);
  }
});
