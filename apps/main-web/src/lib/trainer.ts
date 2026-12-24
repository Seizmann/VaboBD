// Trainer application contract (backend built in parallel):
//   POST /api/v1/me/trainer-application {message, sample_post_id?} -> 201
//   GET  /api/v1/me/trainer-application -> {application:{status,...}} | 404
// Parsing is defensive about wrapper shape so either form works.

export interface TrainerApplication {
  id?: string;
  status: string;
  message?: string;
  sample_post_id?: string | null;
  created_at?: string;
  reviewed_at?: string | null;
  rejection_reason?: string | null;
}

export function parseTrainerApplication(data: unknown): TrainerApplication | null {
  if (!data || typeof data !== "object") return null;
  const d = data as { application?: unknown };
  const app = (d.application ?? data) as Partial<TrainerApplication> | null;
  if (!app || typeof app !== "object" || typeof app.status !== "string" || !app.status) {
    return null;
  }
  return app as TrainerApplication;
}

export const TRAINER_STATUS_LABEL: Record<string, string> = {
  pending: "আবেদন review-তে আছে",
  approved: "আপনি Trainer",
  rejected: "আগের আবেদন গৃহীত হয়নি",
};

export function trainerStatusLabel(status: string): string {
  return TRAINER_STATUS_LABEL[status] ?? status;
}

/** trainer_status axis: none | pending | approved | revoked. */
export function isApprovedTrainer(trainerStatus: string | undefined): boolean {
  return trainerStatus === "approved";
}
