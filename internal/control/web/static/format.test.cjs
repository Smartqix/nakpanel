const test = require('node:test'), assert = require('node:assert/strict'), format = require('./format.js');

test('dates name their time zone', () => {
 assert.equal(format.time('2026-12-24T05:28:41+02:00'), '24 Dec 2026, 03:28 UTC');
 assert.equal(format.day('2026-12-24T05:28:41+02:00'), '24 Dec 2026');
 for (const missing of ['', null, undefined, 'not a date', '0001-01-01T00:00:00Z']) {
  assert.equal(format.time(missing), 'Unknown');
  assert.equal(format.ago(missing), 'Unknown time');
 }
});

test('relative times use the same words as the server', () => {
 const now = Date.parse('2026-12-24T12:00:00Z'), minute = 60000, hour = 60*minute, day = 24*hour;
 for (const [age, want] of [[minute/2, 'just now'], [-minute/2, 'just now'], [minute, '1 minute ago'], [59*minute, '59 minutes ago'],
  [hour, '1 hour ago'], [23*hour, '23 hours ago'], [25*hour, 'yesterday'], [49*hour, '2 days ago'], [40*day, '14 Nov 2026'],
  [-5*minute, 'in 5 minutes'], [-hour, 'in 1 hour'], [-3*day, 'in 3 days']]) assert.equal(format.ago(now-age, now), want);
});

test('sizes match the server', () => {
 // display_test.go holds the server to the same list.
 const mb = 2**20, gb = 2**30, tb = 2**40;
 for (const [size, want] of [[-1, '0 B'], [0, '0 B'], [1023, '1023 B'], [1024, '1 KB'], [1536, '1.5 KB'], [1048575, '1 MB'], [20*mb, '20 MB'],
  [366*mb, '366 MB'], [1536*mb, '1.5 GB'], [5*gb, '5 GB'], [10752*mb, '10.5 GB'], [3*tb, '3 TB'], [5000*tb, '5000 TB']]) assert.equal(format.size(size), want);
 for (const [size, want] of [[-1, 'unlimited'], [0, '0 MB'], [512, '512 MB'], [5120, '5 GB']]) assert.equal(format.megabytes(size), want);
});

test('states read as words', () => {
 for (const [value, want] of [['ready', 'Ready'], ['waiting_retry', 'Waiting retry'], ['', 'Unknown'], [undefined, 'Unknown']]) assert.equal(format.state(value), want);
});
