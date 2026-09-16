import { useEffect, useMemo, useState } from "react";
import { CheckCircle2, ClipboardCheck, Share2, ShieldAlert } from "lucide-react";
import { createGenerationReceipt, updateGenerationReceipt, type GenerationReceipt } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ShareableOutcomeModal } from "@/components/outcomes/ShareableOutcomeModal";

type Props = {
  artifactType: "resume" | "cover_letter";
  artifactId?: string | null;
  targetRole?: string;
  companyName?: string;
  jobDescription: string;
  candidateEvidence: string;
};

function keyPhrases(text: string): string[] {
  const words = text.toLowerCase().match(/[a-z][a-z+#.-]{3,}/g) || [];
  const stop = new Set(["with", "that", "this", "from", "your", "have", "will", "into", "about", "role", "team", "work", "years"]);
  return [...new Set(words.filter((word) => !stop.has(word)))].slice(0, 8);
}

export function GenerationEvidenceReceipt({ artifactType, artifactId, targetRole, companyName, jobDescription, candidateEvidence }: Props) {
  const [receipt, setReceipt] = useState<GenerationReceipt | null>(null);
  const [saving, setSaving] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  const requirements = useMemo(() => keyPhrases(jobDescription), [jobDescription]);
  const evidenceText = candidateEvidence.toLowerCase();
  const evidence = requirements.filter((requirement) => evidenceText.includes(requirement));
  const gaps = requirements.filter((requirement) => !evidence.includes(requirement));

  useEffect(() => {
    if (!jobDescription.trim() || !candidateEvidence.trim()) return;
    let cancelled = false;
    setSaving(true);
    createGenerationReceipt({ artifact_type: artifactType, artifact_id: artifactId || undefined, target_role: targetRole, company_name: companyName, requirements, evidence, gaps, verification_status: "needs_review", user_confirmed: false })
      .then((created) => { if (!cancelled) setReceipt(created); })
      .catch(() => { /* generation remains usable if the optional receipt service is unavailable */ })
      .finally(() => { if (!cancelled) setSaving(false); });
    return () => { cancelled = true; };
  }, [artifactType, artifactId, targetRole, companyName, jobDescription, candidateEvidence, requirements, evidence, gaps]);

  const verify = async () => {
    if (!receipt) return;
    setSaving(true);
    try {
      await updateGenerationReceipt(receipt.id, { verification_status: "verified", user_confirmed: true });
      setReceipt({ ...receipt, verification_status: "verified", user_confirmed: true });
    } finally { setSaving(false); }
  };

  return (
    <>
      <Card className="border-primary/25 bg-primary/5">
        <CardHeader className="pb-3">
          <CardTitle className="text-sm flex items-center gap-2">
            <ClipboardCheck className="w-4 h-4 text-primary" /> Evidence receipt
            <Badge variant="outline" className="ml-auto text-[10px]">
              {receipt?.verification_status === "verified" ? "Verified" : "Needs review"}
            </Badge>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 text-xs">
          <p className="text-muted-foreground">
            Review what this {artifactType === "cover_letter" ? "letter" : "resume"} claims before sending it. No generated claim is treated as verified automatically.
          </p>
          <div className="grid gap-2 sm:grid-cols-3">
            <div>
              <p className="font-semibold mb-1">Requirements</p>
              <p className="text-muted-foreground">{requirements.length ? requirements.join(", ") : "No job evidence supplied"}</p>
            </div>
            <div>
              <p className="font-semibold mb-1 text-emerald-700">Candidate evidence</p>
              <p className="text-muted-foreground">{evidence.length ? evidence.join(", ") : "No matching evidence found"}</p>
            </div>
            <div>
              <p className="font-semibold mb-1 text-amber-700">Gaps to verify</p>
              <p className="text-muted-foreground">{gaps.length ? gaps.join(", ") : "No detected phrase gaps"}</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2 pt-1">
            {receipt?.verification_status === "verified" ? (
              <div className="flex items-center gap-2 text-emerald-700">
                <CheckCircle2 className="w-4 h-4" /> You confirmed this receipt.
              </div>
            ) : (
              <Button size="sm" onClick={verify} disabled={!receipt || saving} className="gap-1.5">
                <ShieldAlert className="w-3.5 h-3.5" /> I reviewed the evidence
              </Button>
            )}
            <Button
              size="sm"
              variant="outline"
              onClick={() => setShareOpen(true)}
              className="gap-1.5 ml-auto"
            >
              <Share2 className="w-3.5 h-3.5" /> Share Authenticity Artifact
            </Button>
          </div>
        </CardContent>
      </Card>

      <ShareableOutcomeModal
        open={shareOpen}
        onOpenChange={setShareOpen}
        data={{
          id: receipt?.id,
          artifactType,
          title: `${artifactType === "cover_letter" ? "Cover Letter" : "Resume"} Evidence Receipt`,
          targetRole: targetRole || "Target Position",
          companyName: companyName || "Target Company",
          verificationStatus: receipt?.verification_status,
          requirements,
          evidence,
          gaps,
          timestamp: receipt?.created_at,
        }}
      />
    </>
  );
}

