// Reports every component and pad on the front PCB, in mil.
const out = [];
for (const c of await eda.pcb_PrimitiveComponent.getAll()) {
  const pads = await eda.pcb_PrimitiveComponent.getAllPinsByPrimitiveId(c.getState_PrimitiveId());
  out.push({
    id: c.getState_PrimitiveId(), ref: c.getState_Designator(), x: c.getState_X(), y: c.getState_Y(), rotation: c.getState_Rotation(),
    pads: pads.map(p => ({ number: p.getState_PadNumber(), net: p.getState_Net() || '', x: p.getState_X(), y: p.getState_Y(), layer: p.getState_Layer(), pad: p.getState_Pad() })),
  });
}
return out;
