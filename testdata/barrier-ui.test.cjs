const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html=readFileSync(join(__dirname, '..', 'index.html'), 'utf8');
const script = html.split('<script>')[1].split('</script>')[0];
const startup = "$('refresh').onclick=refresh;persist();selectUI();refresh();";
assert.ok(script.includes(startup));
const methods = script.slice(0, script.indexOf(startup));
const base = 1796652800;
function element(tag = '') {
  const classes = new Set();
  return {
    tag, textContent: '', children: [], dataset: {}, style: {}, attributes: {},
    setAttribute(name, value) { this.attributes[name] = value; },
    classList: {
      add: name => classes.add(name), remove: name => classes.delete(name),
      contains: name => classes.has(name),
      toggle: (name, on) => on ? classes.add(name) : classes.delete(name)
    },
    querySelectorAll: () => [],
    addEventListener() {}, focus() {}, select() {},
    replaceChildren() { this.children.length = 0; this.textContent = ''; },
    append(...children) { this.children.push(...children); }
  };
}
function render(windows, now, { minutes, mode = 'live', click, select, saved, windowsByCrossing, conflicts, page = 'http://localhost/', browser = {}, fetchImpl } = {}) {
  const elements = new Map();
  const buttons = [...html.matchAll(/<button[^>]*data-(mode|origin)="([^"]+)"/g)]
    .map(([, key, value]) => {const el=element('button'); el.dataset[key]=value; return el;});
  const document = {
    querySelectorAll: selector => buttons.filter(b => b.dataset[selector.slice(6,-1)]),
    createElement: element,
    getElementById(id) { if(!elements.has(id)) elements.set(id, element()); return elements.get(id); }
  };
  const storage = new Map(saved ? [['crossingwatch.v4',JSON.stringify(saved)]] : []);
  const ctx = vm.createContext({
    localStorage: {getItem:key=>storage.get(key),setItem:(key,value)=>storage.set(key,value)},
    document, URL, URLSearchParams, location: new URL(page), navigator: browser,
    AbortController, setTimeout, clearTimeout, fetch: fetchImpl,
    Date: class extends Date { static now() { return now*1000; } },
    windows, minutes, mode, windowsByCrossing, conflicts, fetched: now
  });
  vm.runInContext(methods + `
    snap={mode, fetched, windows:windowsByCrossing??{serpentine:windows},crossingConflicts:{serpentine:conflicts}};
    if (minutes !== undefined) {pref.mode='manual'; pref.minutes.serpentine=minutes;}
    selectUI();
  `, ctx);
  const picker=elements.get('crossing-select');
  const initial=picker.value;
  if(select){picker.value=select; picker.onchange({currentTarget:picker});}
  if (click) buttons.find(b => b.dataset[click[0]]===click[1]).onclick();
  const text = n => [n.textContent, ...n.children.map(text)].join(' ');
  return {
    buttons, elements, ctx, initial, crossing: picker.value, saved: JSON.parse(storage.get('crossingwatch.v4')||'null'),
    rows: elements.get('windows').children.filter(n => n.className === 'window'),
    listed: text(elements.get('windows')),
    headline: elements.get('headline').textContent,
    bands: elements.get('timeline').children.filter(n => n.tag === 'i')
  };
}
const windowAt = (start, end, riskEnd) => ({
  start: base+start, end: base+end, riskStart: base+start-60, riskEnd: base+riskEnd,
  trains: [{direction:'N', kind:'DART', eta:base+end-45}]
});
test('an expired closure estimate does not paint a row or band while its timing risk remains', () => {
  const v = render([windowAt(-180, -10, 30)], base);
  assert.equal(v.rows.length, 0);
  assert.equal(v.bands.length, 0);
  assert.equal(v.headline, 'Timing uncertain');
});
test('an arrival exactly at the nominal end is not a nominal wait', () => {
  const v = render([windowAt(-135, 60, 120)], base, {minutes:1});
  assert.equal(v.headline, 'Timing uncertain');
  assert.equal(v.bands.length,1);
});
test('one timeline stripes only the overlap and leaves a real gap unpainted', () => {
  const v = render([windowAt(100, 295, 540),windowAt(280, 460, 700),windowAt(520, 600, 750)], base);
  assert.equal(v.rows.length, 3);
  assert.deepEqual(v.bands.map(n=>n.className),[undefined,'overlap',undefined,undefined]);
  const seconds = n=>Math.round(Number.parseFloat(n)*18);
  assert.deepEqual(v.bands.map(n=>[seconds(n.style.left),seconds(n.style.width)]),
    [[100,180],[280,15],[295,165],[520,80]]);
  assert.equal(v.elements.get('overlap-key').classList.contains('hidden'),false);
  assert.equal(v.headline,'Several delays possible');
  assert.match(v.listed,/When estimates overlap/);
  assert.doesNotMatch(v.listed, /DART|opposing/i);
});
test('touching estimates create neither a reopening gap nor a striped overlap', () => {
  const v=render([windowAt(0,195,255),windowAt(195,390,450)],base,{minutes:1});
  assert.equal(v.headline,'Several delays possible');
  assert.equal(v.bands.length,2);
  assert.ok(v.bands.every(n=>!n.className));
  assert.equal(v.elements.get('overlap-key').classList.contains('hidden'),true);
});
test('overlap is clipped to the visible timeline and does not hide the arrival marker', () => {
  const v=render([windowAt(-60,60,120),windowAt(-20,120,170)],base,{minutes:1});
  assert.equal(v.bands[0].style.left,'0%');
  assert.equal(v.bands[0].className,'overlap');
  assert.equal(v.elements.get('timeline').children.filter(n=>n.tag==='b').length,1);
});
test('a long chain never supplies a merged wait countdown', () => {
  const v = render([windowAt(0,195,255),windowAt(160,420,480),windowAt(405,643,703)],base,{minutes:1});
  assert.equal(v.rows.length,3);
  assert.equal(v.bands.filter(n=>n.className==='overlap').length,2);
  assert.equal(v.headline,'Several delays possible');
  assert.doesNotMatch(v.headline,/Possible wait/);
});
test('a single predicted cycle still gives an estimated wait', () => {
  const v=render([windowAt(0,195,255)],base,{minutes:1});
  assert.equal(v.headline,'Possible wait ~3 min');
  assert.equal(v.rows.length,1);
});
test('no expired estimates or estimates beyond thirty minutes appear in the display', () => {
  const v = render([windowAt(-180, -10, 30),windowAt(1800,2000,2100)], base+30);
  assert.equal(v.bands.length, 1);
  const noEst = render([windowAt(-180,-10,30),windowAt(1900,2000,2100)],base+30);
  assert.equal(noEst.rows.length,0);
  assert.equal(noEst.bands.length, 0);
  assert.equal(noEst.headline, 'No delay estimated');
});
test('partial and local unresolved feeds show a warning instead of trip advice', () => {
  const partial = render([windowAt(-135, 60, 120)], base, {mode:'partial', minutes:0});
  assert.equal(partial.headline, 'No reliable forecast');
  assert.match(partial.listed, /Timing may change/);
  const unresolved = render([windowAt(-135, 60, 120)], base, {conflicts:['uncertain'], minutes:0});
  assert.equal(unresolved.headline, 'Timing uncertain');
  assert.equal(unresolved.elements.get('feed').textContent, 'Limited train data');
  assert.match(unresolved.listed,/Timing may change/);
});

test('there is one labelled native crossing selector with five in-order options', () => {
  assert.match(html, /<label for="crossing-select">Which crossing\?<\/label>/);
  assert.equal((html.match(/<select id="crossing-select"/g)||[]).length,1);
  assert.doesNotMatch(html,/data-crossing=/);
  const options=html.split('<select id="crossing-select"')[1].split('</select>')[0];
  assert.deepEqual([...options.matchAll(/<option value="([^"]+)"/g)].map(x=>x[1]),
    ['lansdowne','serpentine','sandymount','sydney','merrion']);
});
test('changing any crossing refreshes the forecast and saves the selection', () => {
  for(const id of ['lansdowne','serpentine','sandymount','sydney','merrion']){
    const initial=id==='serpentine'?'lansdowne':'serpentine';
    const v=render([],base,{select:id,saved:{crossing:initial},
      windowsByCrossing:{[id]:[windowAt(-75,65,125)]}});
    assert.equal(v.initial,initial);
    assert.equal(v.crossing,id);
    assert.equal(v.saved.crossing,id);
    assert.equal(v.headline,'Delay expected now');
    assert.equal(v.rows.length,1);
  }
});
test('switching crossing recalls its own manual travel time', () => {
  const v=render([],base,{select:'merrion',saved:{
    crossing:'serpentine',mode:'manual',minutes:{serpentine:3,merrion:9}
  }});
  assert.equal(v.elements.get('minutes').value,9);
  assert.match(v.elements.get('arrival').textContent,/ · 9 min$/);
  assert.equal(v.saved.minutes.serpentine,3);
});
test('Manual mode shows travel time and hides the origin controls', () => {
  const v=render([],base,{click:['mode','manual']});
  assert.equal(v.elements.get('manualPanel').classList.contains('hidden'),false);
  assert.equal(v.elements.get('originPanel').classList.contains('hidden'),true);
});


test('first visit shows a usable crossing estimate without a trip or location permission', () => {
  const v = render([windowAt(-20,60,120)],base);
  assert.equal(v.headline,'Delay expected now');
  assert.equal(v.rows.length,1);
  assert.equal(v.elements.get('arrival').classList.contains('hidden'),true);
  assert.equal(v.elements.get('arrival-key').classList.contains('hidden'),true);
  assert.match(html, /<details class="panel journey" id="journey">/);
  assert.ok(html.indexOf('id="schedule-label"')<html.indexOf('id="journey"'));
  assert.equal(v.elements.get('minutes').value,'');
});
test('Share sends only the root HTTPS address, not query, fragment, or saved places', async () => {
  const sent=[];
  const v=render([],base,{
    page:'https://example.test/path?lat=53.3#private',
    browser:{share:async payload=>sent.push(payload)},
    saved:{points:{home:{lat:53.3,lon:-6.2}}}
  });
  await v.elements.get('share').onclick();
  assert.equal(JSON.stringify(sent),JSON.stringify([{title:'Crossing Watch',url:'https://example.test/'}]));
});
test('Share copies when native sharing is missing; cancelling does not copy', async () => {
  const copied=[];
  const clipboard={writeText:async value=>copied.push(value)};
  const v=render([],base,{page:'https://example.test/?trip=local',browser:{clipboard}});
  await v.elements.get('share').onclick();
  assert.deepEqual(copied,['https://example.test/']);
  assert.equal(v.elements.get('share-status').textContent,'Link copied.');
  const cancel=render([],base,{page:'https://example.test/',browser:{clipboard,share:async()=>{throw Object.assign(new Error(),{name:'AbortError'});}}});
  await cancel.elements.get('share').onclick();
  assert.equal(copied.length,1);
});
test('Share exposes copyable text if unavailable and is hidden in demo', async () => {
  const v=render([],base,{page:'https://example.test/extra'});
  await v.elements.get('share').onclick();
  assert.equal(v.elements.get('share-link').value,'https://example.test/');
  const demo=render([],base,{page:'https://example.test/?demo=1'});
  assert.equal(demo.elements.has('share'),false);
});
test('forecast fetch works with AbortController, even without AbortSignal.timeout', async () => {
  let got;
  const v=render([],base,{fetchImpl:async(url,options)=>{
    got=options; return {ok:true,json:async()=>({mode:'live'})};
  }});
  const value=await vm.runInContext("fetchDeadline('/api/forecast',{cache:'no-store'})",v.ctx);
  assert.equal(value.mode,'live');
  assert.equal(got.cache,'no-store');
  assert.ok(got.signal);
});
