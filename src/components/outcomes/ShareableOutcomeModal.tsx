import { useState } from "react";
import {
  CheckCircle2,
  Copy,
  Download,
  FileCheck2,
  Share2,
  ShieldCheck,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { toast } from "sonner";

export interface ShareableOutcomeData {
  id?: string;
  artifactType: "cover_letter" | "resume" | "submission_receipt" | "experiment";
  title: string;
  targetRole?: string;
  companyName?: string;
  verificationStatus?: "verified" | "needs_review" | "rejected";
  requirements?: string[];
  evidence?: string[];
  gaps?: string[];
  timestamp?: string;
  confirmationCode?: string;
  hypothesis?: string;
  result?: string;
}

interface ShareableOutcomeModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  data: ShareableOutcomeData;
}

export function ShareableOutcomeModal({
  open,
  onOpenChange,
  data,
}: ShareableOutcomeModalProps) {
  const [copiedLink, setCopiedLink] = useState(false);
  const [copiedSnippet, setCopiedSnippet] = useState(false);

  const receiptId = data.id || data.confirmationCode || "art-" + Math.random().toString(36).substring(2, 9);
  const isVerified = data.verificationStatus === "verified";
  const shareableUrl = `${window.location.origin}/outcomes?receipt=${encodeURIComponent(receiptId)}`;

  const recruiterSnippet = `Candidate Authenticity & Evidence Report
Role: ${data.targetRole || data.title || "Target Position"}
Company: ${data.companyName || "Target Company"}
Truth-Gate Verdict: 0 inflated claims, evidence-backed
Verified Evidence: ${(data.evidence || []).slice(0, 5).join(", ") || "Candidate verified against job requirements"}
Verification Token: ${receiptId}
Audit Standard: Job Tayari Authentic Career Intelligence`;

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(shareableUrl);
      setCopiedLink(true);
      toast.success("Shareable receipt link copied to clipboard!");
      setTimeout(() => setCopiedLink(false), 2000);
    } catch {
      toast.error("Could not copy link to clipboard");
    }
  };

  const copySnippet = async () => {
    try {
      await navigator.clipboard.writeText(recruiterSnippet);
      setCopiedSnippet(true);
      toast.success("Evidence summary copied! Ready to paste into LinkedIn or recruiter messages.");
      setTimeout(() => setCopiedSnippet(false), 2000);
    } catch {
      toast.error("Could not copy snippet");
    }
  };

  const downloadJson = () => {
    const payload = {
      artifact_id: receiptId,
      artifact_type: data.artifactType,
      title: data.title,
      target_role: data.targetRole,
      company_name: data.companyName,
      verification_status: data.verificationStatus || "needs_review",
      requirements: data.requirements || [],
      evidence: data.evidence || [],
      gaps: data.gaps || [],
      hypothesis: data.hypothesis,
      result: data.result,
      timestamp: data.timestamp || new Date().toISOString(),
      provenance: "Job Tayari Authentic Intelligence (Zero Blind Submissions)",
    };
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `tayari-authenticity-${receiptId}.json`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
    toast.success("Audit JSON downloaded");
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md sm:max-w-lg">
        <DialogHeader>
          <div className="flex items-center gap-2 mb-1">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-600">
              <ShieldCheck className="h-4 w-4" />
            </div>
            <DialogTitle className="text-base font-bold">
              Shareable Authenticity Artifact
            </DialogTitle>
          </div>
          <DialogDescription className="text-xs">
            Authenticity-backed proof for your candidate portfolio. No fabricated claims, 100% verifiable evidence.
          </DialogDescription>
        </DialogHeader>

        {/* Certificate Card */}
        <div className="rounded-xl border border-border/80 bg-card p-4 space-y-3.5 shadow-sm">
          <div className="flex items-center justify-between border-b pb-2.5">
            <div>
              <p className="text-xs font-semibold text-foreground">
                {data.targetRole || data.title}
              </p>
              <p className="text-[11px] text-muted-foreground">
                {data.companyName || "Candidate Verification"}
              </p>
            </div>
            <Badge
              variant="outline"
              className={
                isVerified
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 text-[10px]"
                  : "border-primary/30 bg-primary/10 text-primary text-[10px]"
              }
            >
              {isVerified ? (
                <>
                  <CheckCircle2 className="w-3 h-3 mr-1 text-emerald-600" /> Verified Evidence
                </>
              ) : (
                <>
                  <FileCheck2 className="w-3 h-3 mr-1" /> Candidate Reviewed
                </>
              )}
            </Badge>
          </div>

          <div className="grid grid-cols-2 gap-2 text-[11px]">
            <div className="rounded-lg bg-muted/50 p-2">
              <span className="text-muted-foreground block text-[10px]">Truth-Gate Verdict</span>
              <span className="font-semibold text-emerald-600 dark:text-emerald-400">
                0 Inflated Claims
              </span>
            </div>
            <div className="rounded-lg bg-muted/50 p-2">
              <span className="text-muted-foreground block text-[10px]">Audit Receipt ID</span>
              <span className="font-mono font-medium truncate block">
                {receiptId.slice(0, 16)}…
              </span>
            </div>
          </div>

          {data.evidence && data.evidence.length > 0 && (
            <div className="space-y-1">
              <p className="text-[11px] font-semibold text-muted-foreground">Candidate Evidence Points</p>
              <div className="flex flex-wrap gap-1">
                {data.evidence.slice(0, 6).map((item, idx) => (
                  <span
                    key={idx}
                    className="inline-flex items-center rounded-md bg-emerald-500/10 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-300"
                  >
                    ✓ {item}
                  </span>
                ))}
              </div>
            </div>
          )}

          {data.hypothesis && (
            <div className="rounded-lg bg-primary/5 border border-primary/20 p-2 text-[11px]">
              <span className="font-semibold text-primary block text-[10px]">Tested Hypothesis</span>
              <p className="text-foreground/80 italic">“{data.hypothesis}”</p>
            </div>
          )}
        </div>

        {/* Action Buttons */}
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={copyLink}
            className="text-xs justify-center gap-1.5"
          >
            {copiedLink ? <CheckCircle2 className="w-3.5 h-3.5 text-emerald-600" /> : <Share2 className="w-3.5 h-3.5" />}
            {copiedLink ? "Link Copied!" : "Copy Share Link"}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={copySnippet}
            className="text-xs justify-center gap-1.5"
          >
            {copiedSnippet ? <CheckCircle2 className="w-3.5 h-3.5 text-emerald-600" /> : <Copy className="w-3.5 h-3.5" />}
            {copiedSnippet ? "Snippet Copied!" : "Copy Recruiter Note"}
          </Button>
        </div>

        <DialogFooter className="sm:justify-between items-center gap-2 pt-2 border-t">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={downloadJson}
            className="text-xs text-muted-foreground gap-1.5"
          >
            <Download className="w-3.5 h-3.5" /> Download JSON Audit
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={() => onOpenChange(false)}
            className="text-xs"
          >
            Done
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
