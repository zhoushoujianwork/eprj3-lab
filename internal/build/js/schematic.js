// Places every part, then wires every connected pin by net name.
const { parts, nets, power, nc } = __CLI__.args;
const found = {};
for (const lcsc of new Set(parts.map(p => p.lcsc))) {
  const d = (await eda.lib_Device.getByLcscIds([lcsc]))[0];
  if (!d) throw new Error('库里没有 ' + lcsc);
  found[lcsc] = d;
}
for (const p of parts) {
  const d = found[p.lcsc];
  const text = (d.name + ' ' + d.description).toLowerCase();
  if (!text.includes(p.value.toLowerCase())) throw new Error(`${p.ref}：${p.lcsc} 是“${d.name} ${d.description}”，不是 ${p.value}`);
}
const pinsOf = {};
for (const p of parts) {
  const [x, y, rot] = p.sch;
  const c = await eda.sch_PrimitiveComponent.create(found[p.lcsc], x, y, undefined, rot, false);
  if (!c) throw new Error('放置失败 ' + p.ref);
  const id = c.getState_PrimitiveId();
  if (!(await eda.sch_PrimitiveComponent.modify(id, { designator: p.ref }))) throw new Error('位号设置失败 ' + p.ref);
  pinsOf[p.ref] = (await eda.sch_PrimitiveComponent.getAllPinsByPrimitiveId(id)).map(q => ({
    obj: q, number: q.getState_PinNumber(), name: q.getState_PinName(), x: q.getState_X(), y: q.getState_Y(), out: ((q.getState_Rotation() % 360) + 360) % 360,
  }));
}
// A pin is addressed by number, or by a name only one pin has.
const find = full => {
  const [ref, key] = full.split(/\.(.*)/);
  const pins = pinsOf[ref];
  const byNumber = pins.filter(q => q.number === key);
  const hit = byNumber.length ? byNumber : pins.filter(q => q.name === key);
  if (hit.length !== 1) throw new Error(`${full}：匹配到 ${hit.length} 个引脚，可用 ${pins.map(q => q.number + '/' + q.name).join(' ')}`);
  if (hit[0].used) throw new Error(`${full} 重复使用`);
  hit[0].used = true;
  return hit[0];
};
const step = { 0: [1, 0], 90: [0, 1], 180: [-1, 0], 270: [0, -1] };
const resolved = {};
for (const [net, list] of Object.entries(nets)) {
  const pins = list.map(full => ({ full, ref: full.split('.')[0], ...find(full) }));
  resolved[net] = pins.map(p => p.ref + '.' + p.number);
  const joined = new Set();
  // Two pins that face each other in line get one wire instead of two stubs.
  for (const a of pins) {
    const [dx, dy] = step[a.out];
    const b = pins.find(p => !joined.has(p) && p.ref !== a.ref && p.out === (a.out + 180) % 360
      && (p.x - a.x) * dy === (p.y - a.y) * dx && (p.x - a.x) * dx + (p.y - a.y) * dy > 0 && Math.hypot(p.x - a.x, p.y - a.y) <= 120);
    if (joined.has(a) || !b) continue;
    if (!(await eda.sch_PrimitiveWire.create([a.x, a.y, b.x, b.y], net))) throw new Error(`连线失败 ${a.full} ${b.full}`);
    joined.add(a).add(b);
  }
  for (const p of pins) {
    if (joined.has(p)) continue;
    const kind = pinsOf[p.ref].length === 2 && power[net];
    const [dx, dy] = step[p.out];
    const len = kind ? 10 : 50;
    const x = p.x + dx * len, y = p.y + dy * len;
    if (kind) {
      // The symbol names the net, so the wire carries no text of its own.
      const flip = kind === 'Ground' ? p.out === 90 : p.out === 270;
      if (!(await eda.sch_PrimitiveComponent.createNetFlag(kind, net, x, y, flip ? 180 : 0))) throw new Error('电源符号失败 ' + p.full);
      if (!(await eda.sch_PrimitiveWire.create([p.x, p.y, x, y]))) throw new Error('连线失败 ' + p.full);
    } else if (!(await eda.sch_PrimitiveWire.create([p.x, p.y, x, y], net))) throw new Error('连线失败 ' + p.full);
  }
}
for (const full of nc) {
  const pin = find(full);
  pin.obj.setState_NoConnected(true);
  await pin.obj.done();
}
const loose = Object.entries(pinsOf).flatMap(([ref, pins]) => pins.filter(q => !q.used).map(q => `${ref}.${q.number}/${q.name}`));
if (loose.length) throw new Error('这些引脚既没有连接也没有声明为 nc：' + loose.join(' '));
if (!(await eda.sch_Document.save())) throw new Error('原理图保存失败');
return resolved;
