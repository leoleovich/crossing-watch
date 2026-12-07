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
    addEventListener() {},
    replaceChildren() { this.children.length = 0; this.textContent = ''; },
    append(...children) { this.children.push(...children); }
  };
}
function render(windows, now, { minutes, mode = 'live', click, select, saved, windowsByCrossing } = {}) {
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
    document, URLSearchParams, location: { protocol: 'http:', search: '' },
    Date: class extends Date { static now() { return now*1000; } },
    windows, minutes, mode, windowsByCrossing, fetched: now
  });
  vm.runInContext(methods + `
    snap={mode, fetched, windows:windowsByCrossing??{serpentine:windows}};
    if (minutes !== undefined) {pref.mode='manual'; pref.minutes.serpentine=minutes;}
    selectUI();
  `, ctx);
  const picker=elements.get('crossing-select');
  const initial=picker.value;
  if(select){picker.value=select; picker.onchange({currentTarget:picker});}
  if (click) buttons.find(b => b.dataset[click[0]]===click[1]).onclick();
  const text = n => [n.textContent, ...n.children.map(text)].join(' ');
  return {
    buttons, elements, initial, crossing: picker.value, saved: JSON.parse(storage.get('crossingwatch.v4')||'null'),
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
test('an expired estimate is only a risk band and note, not a closure row', () => {
  const v = render([windowAt(-180, -10, 30)], base);
  assert.equal(v.rows.length, 0);
  assert.match(v.listed, /Timing uncertainty remains/);
  assert.equal(v.headline, 'Timing uncertain now');
  assert.deepEqual(v.bands.map(n=>n.className), ['risk']);
});
test('an arrival exactly at the nominal end is not a nominal wait', () => {
  const v = render([windowAt(-135, 60, 120)], base, {minutes:1});
  assert.equal(v.headline, 'Possible delay');
});
test('a pending window retains its row alongside risk from an expired estimate', () => {
  const v = render([windowAt(-180, -10, 30), windowAt(100, 295, 355)], base);
  assert.equal(v.rows.length, 1);
  assert.match(v.listed, /Timing uncertainty remains/);
  assert.equal(v.bands.filter(n=>n.className==='risk').length, 2);
});
test('expired uncertainty is removed at its end', () => {
  const v = render([windowAt(-180, -10, 30)], base+30);
  assert.equal(v.bands.length, 0);
  assert.doesNotMatch(v.listed, /Timing uncertainty remains/);
});
test('a partial feed keeps estimates provisional, never gives departure advice', () => {
  const v = render([windowAt(-135, 60, 120)], base, {mode:'partial', minutes:0});
  assert.equal(v.headline, 'No reliable forecast');
  assert.match(v.listed, /provisional estimates/);
});

test('there is one labelled native crossing selector with five in-order options', () => {
  assert.match(html, /<label for="crossing-select">Crossing<\/label>/);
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
    assert.equal(v.headline,'Disruption predicted now');
    assert.equal(v.rows.length,1);
  }
});
test('switching crossing recalls its own manual travel time', () => {
  const v=render([],base,{select:'merrion',saved:{
    crossing:'serpentine',mode:'manual',minutes:{serpentine:3,merrion:9}
  }});
  assert.equal(v.elements.get('minutes').value,9);
  assert.match(v.elements.get('arrival').textContent,/^9 min/);
  assert.equal(v.saved.minutes.serpentine,3);
});
test('Manual mode shows travel time and hides the origin controls', () => {
  const v=render([],base,{click:['mode','manual']});
  assert.equal(v.elements.get('manualPanel').classList.contains('hidden'),false);
  assert.equal(v.elements.get('originPanel').classList.contains('hidden'),true);
});
