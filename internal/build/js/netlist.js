// Reads the netlist and the schematic DRC as the editor computes them.
await eda.sch_Document.waitForAllDocsConsistent({ timeoutMs: 30000 });
const file = await eda.sch_ManufactureData.getNetlistFile('check');
if (!file) throw new Error('网表导出失败');
const drc = await eda.sch_Drc.check(true, false, true);
return { netlist: JSON.parse(await file.text()), drc };
