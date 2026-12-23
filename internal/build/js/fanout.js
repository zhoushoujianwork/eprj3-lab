// Draws the ground vias and the short tracks to their pads.
const { vias, net, hole, diameter, width } = __CLI__.args;
for (const v of vias) {
  if (!(await eda.pcb_PrimitiveVia.create(net, v.x, v.y, hole, diameter))) throw new Error('过孔失败 ' + v.pad);
  if (!(await eda.pcb_PrimitiveLine.create(net, v.layer, v.padX, v.padY, v.x, v.y, width))) throw new Error('接地走线失败 ' + v.pad);
}
return vias.length;
