// Saves and runs every DRC rule.
if (!(await eda.pcb_Document.save())) throw new Error('PCB 保存失败');
const r = await eda.pcb_Drc.checkDetailed({});
return {
  drc: r.state === 'passed' && r.totalCount === 0 && r.failedItems === 0 ? 'passed' : `${r.state}，${r.totalCount} 处问题`,
  violations: r.violations,
  lines: (await eda.pcb_PrimitiveLine.getAll()).length,
  vias: (await eda.pcb_PrimitiveVia.getAll()).length,
};
