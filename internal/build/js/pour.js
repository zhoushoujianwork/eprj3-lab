// Fills the net on both copper layers, 20 mil inside the board edge.
const { net, width, height } = __CLI__.args;
for (const layer of [1, 2]) {
  const area = eda.pcb_MathPolygon.createPolygon(['R', 20, height - 20, width - 40, height - 40, 0, 40]);
  if (!(await eda.pcb_PrimitivePour.create(net, layer, area))) throw new Error('铺铜失败，层 ' + layer);
}
return (await eda.pcb_PrimitivePour.rebuildAllCopperRegions()).length;
