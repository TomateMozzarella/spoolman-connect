import test from 'node:test';
import assert from 'node:assert/strict';
import {bookedUsageGroups} from './booking-groups.js';
import {createJobReader, indexJobUsage, jobUsage} from './job-usage-data.js';

import {filamentMass} from './filament.js';

const start = Date.parse('2026-12-26T11:46:00Z');
const at = (seconds) => new Date(start + seconds * 1000).toISOString();
const key = (machine, seconds) => machine + '/' + BigInt(start + seconds * 1000) * 1000000n;

test('job attribution requires printer, machine ID and the host print interval', () => {
  const first = {job:key('"7"', 10), mm:300, grams:.9, spool_id:59, state:'confirmed'};
  const index = indexJobUsage([
    {device:'core', tool:'0', history:[first, {...first, job:key('7', 20), mm:100, grams:.3},
      {...first, job:key('7', 60), mm:900}, {...first, job:key('7', -1), mm:900}],
      pending_print:{job:key('7', 12)}, pending_mm:100, pending_spool_id:59},
    {device:'xl', tool:'0', history:[first]},
    {device:'core', tool:'2', open_prints:{id:{job:key('7', 6), mm:40}}},
  ]);
  const result = jobUsage(index, {device_id:'core', device_job_id:'7', started:at(0), ended:at(60)});
  assert.deepEqual(result.map(({tool,spoolID,status,mm})=>[tool,spoolID,status,mm]), [
    ['0',59,'confirmed',400],['0',59,'needsReview',100],['2',0,'toBook',40],
  ]);
  assert.equal(jobUsage(index, {device_id:'core', device_job_id:'7', started:at(60), ended:at(90)})[0].mm,900);
  assert.deepEqual(jobUsage(index, {device_id:'xl',device_job_id:'7',started:'invalid'}),[]);
});

test('outside-print history groups close bookings without crossing a print, spool or time gap', () => {
  const row = {device:'core',tool:'0'};
  const sample = (time, extra = {}) => ({at:at(time), mm:20, spool_id:59, state:'confirmed', row, ...extra});
  const entries = [sample(500),sample(465),sample(447),sample(410),
    sample(400,{row:{device:'xl',tool:'0'}}),sample(390,{job:'known'}),sample(380),sample(340,{spool_id:60}),
    sample(330),sample(10),sample(9,{state:'assumed'})];
  const groups = bookedUsageGroups(entries);
  assert.deepEqual(groups.map(g=>g.length),[4,1,1,1,1,1,1,1]);
  assert.equal(groups[0].reduce((sum,item)=>sum+item.mm,0),80);
});

test('allows host job creation delay only when name and booking time corroborate', () => {
  const base = {job:key('7', -1), name:'Part.bgcode', mm:30, at:at(2), spool_id:59, state:'confirmed'};
  const index = indexJobUsage([{device:'core',tool:'0',history:[
    base, {...base, name:'Other.bgcode', mm:300}, {...base, at:at(-1), mm:300}, {...base, job:key('7',-4), mm:300},
  ]}]);
  const result = jobUsage(index, {device_id:'core', device_job_id:'7', path:'/usb/Part.bgcode', started:at(0), ended:at(8)});
  assert.equal(result.length,1);
  assert.equal(result[0].mm,30);
});

test('matches early open and pending bookings with the same job name', () => {
  const early = {job:key('7', -1), name:'Part.bgcode', mm:30};
  const index = indexJobUsage([
    {device:'core',tool:'0',pending_print:early,pending_mm:30,pending_spool_id:59},
    {device:'core',tool:'1',open_prints:{valid:early,wrong:{...early,name:'Other.bgcode'}}},
    {device:'core',tool:'2',open_prints:{old:{...early,job:key('7',-3)}}},
  ]);
  const result = jobUsage(index, {device_id:'core',device_job_id:'7',display_name:'Part.bgcode',started:at(0),ended:at(8)});
  assert.deepEqual(result.map(({status,mm})=>[status,mm]), [['needsReview',30],['toBook',30]]);
});

test('converts measured extrusion to grams only with a valid spool profile', () => {
  assert.equal(filamentMass(1000,{diameter:2,density:1}),Math.PI);
  assert.equal(filamentMass(1000,{diameter:2}),0);
});

test('cancels a queued read and keeps a shared read alive for other cells', async () => {
  const calls = new Map();
  const host = new AbortController();
  const read = createJobReader({signal:host.signal,client:{getJob({path},signal) {
    return new Promise((resolve,reject) => {
      calls.set(path.job_id,{resolve,signal});
      signal.addEventListener('abort',()=>reject(signal.reason),{once:true});
    });
  }}});
  const first = new AbortController();
  const last = new AbortController();
  const abandoned = read('one',first.signal);
  const shared = read('one');
  const extra = ['two','three','four'].map(id=>read(id));
  const queued = read('five',last.signal);
  const stoppedQueued = assert.rejects(queued,{name:'AbortError'});
  const stoppedFirst = assert.rejects(abandoned,{name:'AbortError'});
  first.abort();
  last.abort();
  await Promise.all([stoppedQueued,stoppedFirst]);
  assert.equal(calls.get('one').signal.aborted,false);
  for (const [id,call] of calls) call.resolve(id);
  assert.equal(await shared,'one');
  await Promise.all(extra);
  assert.deepEqual([...calls.keys()],['one','two','three','four']);
});
