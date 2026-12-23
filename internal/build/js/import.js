// Imports the schematic into the front PCB.
if (!(await eda.pcb_Document.importChanges(undefined, true))) throw new Error('导入 PCB 失败');
return true;
