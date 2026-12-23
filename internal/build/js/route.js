// Starts the official autorouter as a job.
const { ignore } = __CLI__.args;
const job = await eda.pcb_Document.startAutoRouting({ layers: [1, 2], cornerStyle: 0, optimization: 1, existingPrimitiveMode: 'keep', ignoreNets: ignore ? [ignore] : [] });
return typeof job === 'string' ? job : job.jobId;
