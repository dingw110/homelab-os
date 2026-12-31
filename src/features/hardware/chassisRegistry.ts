import type { ComponentType } from "react";
import { chassisModel, h5000m, n150 } from "../../components/chassisModels";
import { H5000Cutaway } from "./H5000Cutaway";
import { N150Stage, type ChassisStageProps } from "./N150Stage";

const stages: Record<"n150" | "h5000m", ComponentType<ChassisStageProps>> = {
  [n150.id]: N150Stage,
  [h5000m.id]: H5000Cutaway,
};

/** The coordinates and artwork of a device model. Unknown models get the N150. */
export function chassisIllustration(id?: string) {
  const model = chassisModel(id);
  return { model, Stage: stages[model.id] };
}
