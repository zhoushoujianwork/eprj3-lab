// Creates the project with one board and opens its schematic page.
const { name, title } = __CLI__.args;
const wait = ms => new Promise(r => setTimeout(r, ms));
const retry = async (what, f) => {
  for (let i = 0; i < 40; i++) {
    const v = await f();
    if (v) return v;
    await wait(500);
  }
  throw new Error(what);
};
const uuid = await eda.dmt_Project.createProject(name, name, undefined, undefined, title);
if (!uuid) throw new Error('新建工程失败，可能已有同名工程');
await wait(1000);
await retry('打开工程失败', () => eda.dmt_Project.openProject(uuid));
await retry('工程没有就绪', () => eda.dmt_Project.waitForReady(uuid, 20000));
// A new project already comes with one board, but it shows up a moment later.
// Adding another gives two pages named P1 that share one file on disk.
const board = await retry('工程里没有出现默认板子', async () => {
  await eda.dmt_Project.waitForReady(uuid, 20000);
  const b = (await eda.dmt_Board.getAllBoardsInfo())[0];
  return b && b.pcb && b.schematic && b.schematic.page.length ? b : undefined;
});
const info = await eda.dmt_Project.getCurrentProjectInfo();
return { uuid, page: board.schematic.page[0].uuid, pcb: board.pcb.uuid, path: info.teamUuid + info.name };
