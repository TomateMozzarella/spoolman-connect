import test from 'node:test';
import assert from 'node:assert/strict';
import {bookedUsageGroups, historyGroups} from './booking-groups.js';
import {createJobReader, indexJobUsage, jobUsage, printUsage, sectionRows, canCorrectSection,
  historyCorrection, historyLines, correctionOptions, spoolFilter, isBooked, usageAmount} from './job-usage-data.js';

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

const first = key('7', 10);
const second = key('7', 90);
const hostJob = {device_id:'xl', device_job_id:'7', started:at(0), ended:at(60)};

test('corrections keep the exact job key across printers, reused numbers and quoted machine IDs', () => {
  const job = key('"7"', 10);
  const entry = {job,section:2,spool_id:9,mm:140,state:'confirmed'};
  const row = {device:'xl',tool:'0',history:[entry,{...entry,job:second,mm:260}]};
  const index = indexJobUsage([row, {...row,device:'core'}]);
  const lines = jobUsage(index, hostJob);
  assert.equal(lines.length,1);
  assert.equal(lines[0].job,job);
  assert.equal(lines[0].row,row);
  assert.equal(lines[0].mm,140);
  assert.deepEqual(printUsage(index,'xl',job),lines);
  assert.equal(printUsage(index,'xl',second)[0].mm,260);
  assert.deepEqual(printUsage(index,'xl',first),[]);
});

test('different local keys in a single host interval cannot be transferred as one section', () => {
  const entry = {job:first,section:1,spool_id:9,mm:100,state:'confirmed'};
  const index = indexJobUsage([{device:'xl',tool:'0',history:[entry,{...entry,job:key('7',20),mm:300}]}]);
  assert.deepEqual(jobUsage(index,hostJob).map(line=>[line.job,line.mm]),[[first,100],[key('7',20),300]]);
});

test('each tool retains its own amounts across shared sections and repeated spools', () => {
  const booked = (section, spool_id, mm) => ({job:first, section, spool_id, mm, state:'confirmed'});
  const index = indexJobUsage([
    {device:'xl',tool:'0', history:[booked(3,9,1000), booked(1,5,3600), booked(2,9,400), booked(2,9,800)]},
    {device:'xl',tool:'1', history:[booked(1,12,800), booked(2,12,400), booked(3,12,1000)]},
    {device:'xl',tool:'2', history:[booked(2,17,500)]},
  ]);
  const lines = jobUsage(index, hostJob);
  assert.equal(lines.reduce((total, entry) => total + entry.mm, 0), 8500);
  const rows = sectionRows(lines);
  assert.deepEqual(rows.map(({number}) => number), [1,2,3]);
  assert.deepEqual(rows.map(({cells}) => ['0','1','2'].map(id => cells.get(id)?.[0].mm)), [
    [3600,800,undefined], [1200,400,500], [1000,1000,undefined],
  ]);
});

test('measured, open and pending usage stay distinct from settled sections', () => {
  const lines = jobUsage(indexJobUsage([{device:'xl',tool:'0',
    history:[{job:first,section:1,spool_id:5,mm:10,state:'confirmed'}],
    pending_mm:15,pending_print:{job:first,section:2},pending_spool_id:5,
    measured:[{job:first,section:3,spool_id:5,mm:20}],
    open_prints:{key:{job:first,section:4,mm:25}},
  }]), hostJob);
  assert.deepEqual(lines.map(({section,status,mm}) => [section,status,mm]), [
    [1,'confirmed',10], [2,'needsReview',15], [3,'jobWaiting',20], [4,'toBook',25],
  ]);
});

test('empty cells have no booking and each unassigned amount keeps its own print key', () => {
  const open = {job:first, section:3, mm:275};
  const lines = jobUsage(indexJobUsage([
    {device:'xl',tool:'2',open_prints:{'123/3':open,'456/3':{...open,mm:50}}},
    {device:'xl',tool:'0',history:[{job:first,section:1,spool_id:5,state:'confirmed',mm:350}]},
  ]), hostJob);
  const [one, three] = sectionRows(lines);
  assert.equal(one.cells.has('2'),false);
  assert.deepEqual(three.cells.get('2').map(line=>[line.status,line.print,line.mm]),[
    ['toBook','123/3',275], ['toBook','456/3',50],
  ]);
  assert.equal(usageAmount(lines.filter(isBooked),'mm'),'350 mm');
});

test('one correction includes confirmed and reviewed deductions without double counting a pending transfer', () => {
  const entry = {job:first, section:3, spool_id:9, state:'confirmed', mm:700, grams:2.1};
  const row = {device:'xl', tool:'0', version:7, history:[entry, {...entry,state:'reviewed',mm:300,grams:.9}]};
  const lines = jobUsage(indexJobUsage([row]), hostJob);
  assert.equal(lines.length,1);
  const [correction] = lines;
  assert.equal(canCorrectSection(lines,correction),true);
  assert.equal(correction.mm, 1000);
  assert.equal(correction.grams, 3);
  assert.equal(correction.row.version, 7);
  assert.equal(correction.status,'reviewed');
  for (const phase of ['credit','debit']) {
    const pending = {...row,pending_mm:1000,pending_print:{job:first,section:3},
      pending_correction:{phase,from_spool_id:9,spool_id:5},pending_spool_id:phase === 'credit' ? 9 : 5};
    const review = jobUsage(indexJobUsage([pending]),hostJob);
    assert.equal(review.reduce((sum,item) => sum + item.mm,0),1000);
    assert.equal(canCorrectSection(review,review[0]), true);
  }
});

test('only settled single-spool sections are correctable', () => {
  const entry = {job:first,section:3,spool_id:9,state:'confirmed',mm:1000};
  for (const changes of [
    {history:[{...entry,section:0}]},
    {history:[{...entry,state:'assumed'}]},
    {history:[entry,{...entry,spool_id:5}]},
    {pending_mm:1,pending_print:{job:second}},
    {active_section:{job:first,section:3}},
    {open_prints:{key:entry}},
    {measured:[entry]},
  ]) {
    const lines = jobUsage(indexJobUsage([{device:'xl',tool:'0',history:[entry],...changes}]),hostJob);
    for (const line of lines) assert.equal(canCorrectSection(lines,line),false);
  }
});

test('history targets the same full section as Jobs across booking outcomes and filters', () => {
  const entry = {job:first, section:3, spool_id:9, mm:700, state:'confirmed'};
  const row = {device:'xl',tool:'0',version:7,history:[entry,{...entry,mm:300,state:'reviewed'},
    {...entry,section:2}, {...entry,job:second}]};
  const other = {...row,tool:'1',history:[{...entry,mm:25}]};
  const index = indexJobUsage([other,row]);
  const lines = jobUsage(index, hostJob);
  const correction = historyCorrection(lines,{...entry,row});
  assert.equal(correction.mm,1000);
  assert.equal(correction.row,row);
  assert.equal(historyCorrection(lines,{...row.history[1],row}),correction);
  assert.equal(historyCorrection(lines,{...entry,row:other}).mm,25);
  assert.equal(historyCorrection(lines,{...entry,job:second,row}),undefined);
  assert.equal(historyCorrection(lines,{...entry,spool_id:10,row}),undefined);
  assert.equal(historyCorrection(lines,{...entry,section:0,row}),undefined);
  assert.equal(historyCorrection(lines,{...entry,row:{...row,device:'mini'}}),undefined);

  const open = {...row,open_prints:{key:{job:first,section:3,mm:50}}};
  const full = jobUsage(indexJobUsage([open]),hostJob);
  assert.equal(historyCorrection(full,{...entry,row:open}),undefined);
  assert.equal(historyCorrection(full,{...entry,row:open,section:2}).mm,700);
});

test('spool choices keep identical labels distinct and omit archived inventory', () => {
  const roll = (id, material, archived=false) => ({id,archived,filament:{name:'Galaxy Black',material}});
  const spools = [roll(81,'PLA'),roll(1,'PLA',true),roll(57,'PETG')];
  const options = correctionOptions(spools);
  assert.deepEqual(options,[
    {label:'Galaxy Black #57',value:57,detail:'PETG'}, {label:'Galaxy Black #81',value:81,detail:'PLA'},
  ]);
  const filter = spoolFilter(key=>key, new Map(spools.map(spool=>[spool.id, spool])));
  const matches = query => options.filter(option=>filter.matches(option,query)).map(option=>option.value);
  assert.deepEqual(matches('black'),[57,81]);
  assert.deepEqual(matches('PLA black'),[81]);
  assert.deepEqual(matches('petg'),[57]);
  assert.deepEqual(matches('#57'),[57]);
  assert.deepEqual(matches('#5'),[]);
});

test('history keeps the full section as a single correction with individual booking outcomes', () => {
  const entry = {job:first, section:3, spool_id:9, mm:700, state:'confirmed'};
  const row = {device:'xl', tool:'0', history:[entry,{...entry,mm:300,state:'reviewed',reason:'timeout'}]};
  const booked = [row.history.map(e=>({...e,row}))];
  const jobLines = printUsage(indexJobUsage([row]), row.device, first);
  const [group] = historyGroups(booked,[],[],'all');
  const lines = historyLines(group.entries,jobLines);
  assert.equal(lines.length,1);
  assert.equal(lines[0].correction,jobLines[0]);
  assert.equal(lines[0].mm,1000);
  assert.deepEqual(lines[0].outcomes.map(o=>o.state),['confirmed','reviewed']);
  assert.equal(lines[0].outcomes[1].reason,'timeout');
});

test('one print groups booked and open tools without counting open amounts or allowing partial corrections', () => {
  const entry = {name:'Part',job:first,section:1,spool_id:9,state:'confirmed',mm:250};
  const open = {name:'Part',job:first,section:1,mm:150};
  const row = {device:'xl',tool:'0',history:[entry],open_prints:{a:open}};
  const other = {device:'xl',tool:'1',open_prints:{b:open}};
  const booked = [[{...entry,row}],[{...entry,job:second,row}]];
  const unbooked = [[{...open,print:'a',row},{...open,print:'b',row:other}]];
  const jobLines = printUsage(indexJobUsage([row,other]),row.device,first);
  const groups = historyGroups(booked,unbooked,[],'all');
  assert.equal(groups.length,2);
  assert.equal(groups[0].unbooked,true);
  const all = historyLines(groups[0].entries,jobLines);
  assert.equal(all.length,3);
  assert.equal(usageAmount(all.filter(isBooked),'mm'), '250 mm');
  const [filtered] = historyGroups(booked,unbooked,[],'recentBookings');
  assert.equal(historyLines(filtered.entries,jobLines)[0].correction,undefined);
  assert.equal(historyGroups(booked,unbooked,[],'toBook')[0].entries.length,2);
});

test('pending correction appears once and remains visible under either history status', () => {
  const entry = {job:first,section:2,spool_id:57,mm:900,state:'confirmed'};
  const row = {device:'indx',tool:'7',history:[entry],pending_mm:900,pending_spool_id:81,
    pending_print:{job:first,section:2},pending_correction:{from_spool_id:57,spool_id:81}};
  const jobLines = printUsage(indexJobUsage([row]),row.device,first);
  for (const filter of ['all','recentBookings','needsReview']) {
    const [group] = historyGroups([[{...entry,row}]],[],[row],filter);
    assert.equal(group.review,true);
    assert.equal(group.entries.length,1);
    assert.equal(historyLines(group.entries,jobLines)[0].correction,jobLines[0]);
  }
  const [pruned] = historyGroups([],[],[row],'needsReview');
  assert.equal(pruned.entries[0].status,'needsReview');
});

test('outside-print sessions use actual sample times and remain read-only', () => {
  const row = {device:'core',tool:'0'};
  const entries = [120,60,0].map((n)=>({row,at:at(n),spool_id:42,mm:n+100,state:'confirmed'}));
  const groups = historyGroups(bookedUsageGroups(entries),[],[],'all');
  assert.equal(groups.length,1);
  const lines = historyLines(groups[0].entries,[]);
  const columns = sectionRows(lines,true);
  assert.deepEqual(columns.map(s=>s.number),[start,start+60000,start+120000]);
  assert.deepEqual(columns.map(s=>s.cells.get('0')[0].mm),[100,160,220]);
  assert.equal(lines.some(line=>line.correction),false);
  assert.equal(usageAmount(lines,'mm'),'480 mm');
});

test('each section total uses stored mass or falls back to the whole measured length', () => {
  const lines = [{mm:120,grams:.5,status:'confirmed'}, {mm:130,grams:.4,status:'reviewed'}];
  assert.equal(usageAmount(lines,'g'), '0.9 g');
  assert.equal(usageAmount([...lines,{mm:100}],'g'), '350 mm');
  assert.equal(usageAmount(lines,'mm'), '250 mm');
  assert.equal(usageAmount([],'mm'), '—');
});
