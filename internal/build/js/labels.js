// Moves the designators and checks that they are upright where they should be.
const { labels } = __CLI__.args;
const mine = async () => Object.fromEntries((await eda.pcb_PrimitiveAttribute.getAll()).filter(a => a.getState_Key() === 'Designator').map(a => [a.getState_Value(), a]));
const before = await mine();
for (const l of labels) {
  if (!before[l.ref]) throw new Error('找不到位号文字 ' + l.ref);
  if (!(await eda.pcb_PrimitiveAttribute.modify(before[l.ref].getState_PrimitiveId(), { x: l.x, y: l.y, rotation: 0, alignMode: 5 }))) throw new Error('位号移动失败 ' + l.ref);
}
const after = await mine();
for (const l of labels) {
  const b = await eda.pcb_Primitive.getPrimitivesBBox([after[l.ref].getState_PrimitiveId()]);
  const off = Math.max(Math.abs((b.minX + b.maxX) / 2 - l.x), Math.abs((b.minY + b.maxY) / 2 - l.y));
  if (off > 5 || after[l.ref].getState_Rotation() % 360 !== 0) throw new Error(`位号 ${l.ref} 没有到位，偏 ${off}`);
}
return true;
