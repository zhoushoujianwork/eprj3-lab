// Moves every part to its place, reads the positions back, draws the outline.
const { parts, width, height, radius } = __CLI__.args;
for (const p of parts) {
  if (!(await eda.pcb_PrimitiveComponent.modify(p.id, { x: p.x, y: p.y, rotation: p.rotation }))) throw new Error('移动失败 ' + p.ref);
}
const now = Object.fromEntries((await eda.pcb_PrimitiveComponent.getAll()).map(c => [c.getState_PrimitiveId(), c]));
for (const p of parts) {
  const c = now[p.id];
  const turn = (((c.getState_Rotation() - p.rotation) % 360) + 360) % 360;
  if (Math.abs(c.getState_X() - p.x) > 0.1 || Math.abs(c.getState_Y() - p.y) > 0.1 || Math.min(turn, 360 - turn) > 0.1) {
    throw new Error(`${p.ref} 实际在 ${c.getState_X()},${c.getState_Y()} 转 ${c.getState_Rotation()}`);
  }
}
const outline = eda.pcb_MathPolygon.createPolygon(['R', 0, height, width, height, 0, radius]);
if (!outline || !(await eda.pcb_PrimitivePolyline.create('', 11, outline, 10))) throw new Error('板框创建失败');
if (!(await eda.pcb_Document.save())) throw new Error('PCB 保存失败');
return true;
