import { useEffect, useMemo, useState } from "react";
import { ArrowRight, Beaker, CheckCircle2, CircleHelp, RotateCcw } from "lucide-react";
import { Link } from "react-router-dom";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";

interface JobSearchExperimentCardProps {
  analyses: number;
  savedJobs: number;
  applied: number;
  interviews: number;
  offers: number;
  latestScore: number | null;
}

const STORAGE_KEY = "tayari_job_search_experiment_v1";

function weekKey() {
  const now = new Date();
  const firstDay = new Date(now.getFullYear(), 0, 1);
  const week = Math.ceil(((now.getTime() - firstDay.getTime()) / 86400000 + firstDay.getDay() + 1) / 7);
  return `${now.getFullYear()}-${week}`;
}

export function JobSearchExperimentCard({
  analyses,
  savedJobs,
  applied,
  interviews,
  offers,
  latestScore,
}: JobSearchExperimentCardProps) {
  const [testedWeek, setTestedWeek] = useState<string | null>(null);

  useEffect(() => {
    try {
      setTestedWeek(window.localStorage.getItem(STORAGE_KEY));
    } catch {
      // Local persistence is an enhancement, not a requirement for the workflow.
    }
  }, []);

  const experiment = useMemo(() => {
    if (analyses === 0) {
      return {
        title: "Test your resume thesis",
        hypothesis: "A focused resume will improve your fit with one target role.",
        signal: "Run one analysis and record the match score.",
        action: "Upload resume",
        to: "/resume",
        evidence: "No baseline yet",
        progress: 0,
      };
    }
    if (savedJobs === 0) {
      return {
        title: "Test your target role",
        hypothesis: "A specific role and location will produce jobs worth pursuing.",
        signal: "Save three jobs that genuinely fit—not just jobs that look interesting.",
        action: "Find matching jobs",
        to: "/jobs",
        evidence: `${latestScore ?? 0}% latest fit score`,
        progress: 33,
      };
    }
    if (applied === 0) {
      return {
        title: "Test your application quality",
        hypothesis: "Tailoring one application to the job evidence will earn a response.",
        signal: "Move one saved job through review and submit only when the evidence is ready.",
        action: "Open review queue",
        to: "/review-queue",
        evidence: `${savedJobs} saved job${savedJobs === 1 ? "" : "s"} ready to inspect`,
        progress: 66,
      };
    }
    if (interviews === 0) {
      return {
        title: "Test your response loop",
        hypothesis: "A timely, specific follow-up will turn an application into a conversation.",
        signal: "Send one evidence-based follow-up and log the response.",
        action: "Open communication hub",
        to: "/communication",
        evidence: `${applied} application${applied === 1 ? "" : "s"} in motion`,
        progress: 80,
      };
    }
    return {
      title: "Test your interview story",
      hypothesis: "A clear evidence-backed story will improve interview conversion.",
      signal: "Complete one practice session and capture one improvement.",
      action: "Practice interview",
      to: "/interview/prep",
      evidence: `${interviews} interview${interviews === 1 ? "" : "s"}${offers ? ` · ${offers} offer${offers === 1 ? "" : "s"}` : ""}`,
      progress: 100,
    };
  }, [analyses, applied, interviews, latestScore, offers, savedJobs]);

  const currentWeek = weekKey();
  const isTested = testedWeek === currentWeek;

  const markTested = () => {
    try {
      window.localStorage.setItem(STORAGE_KEY, currentWeek);
      setTestedWeek(currentWeek);
    } catch {
      setTestedWeek(currentWeek);
    }
  };

  const resetExperiment = () => {
    try {
      window.localStorage.removeItem(STORAGE_KEY);
    } catch {
      // Ignore storage failures; the card remains usable.
    }
    setTestedWeek(null);
  };

  return (
    <Card className="mb-6 overflow-hidden border-primary/25 bg-gradient-to-br from-primary/10 via-background to-accent/10 shadow-sm">
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-primary/15 text-primary">
              <Beaker className="h-4 w-4" aria-hidden="true" />
            </div>
            <div>
              <CardTitle className="text-base font-bold font-display">Build · Measure · Learn</CardTitle>
              <CardDescription className="text-xs">One job-search experiment at a time</CardDescription>
            </div>
          </div>
          <Badge variant={isTested ? "default" : "outline"} className="gap-1 text-[11px]">
            {isTested ? <CheckCircle2 className="h-3 w-3" /> : <CircleHelp className="h-3 w-3" />}
            {isTested ? "Test logged this week" : "Evidence before scale"}
          </Badge>
        </div>
      </CardHeader>
      <CardContent className="space-y-4 pt-0">
        <div className="grid gap-4 lg:grid-cols-[1fr_0.9fr]">
          <div className="rounded-xl border border-border/60 bg-background/70 p-4">
            <p className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-primary">Current hypothesis</p>
            <h3 className="text-base font-semibold text-foreground">{experiment.title}</h3>
            <p className="mt-1 text-sm leading-relaxed text-muted-foreground">“{experiment.hypothesis}”</p>
          </div>
          <div className="rounded-xl border border-border/60 bg-background/70 p-4">
            <p className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">Measure this next</p>
            <p className="text-sm leading-relaxed text-foreground">{experiment.signal}</p>
            <p className="mt-2 text-xs font-medium text-muted-foreground">Observed evidence: <span className="text-foreground">{experiment.evidence}</span></p>
          </div>
        </div>
        <div className="space-y-2">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span>Search loop progress</span>
            <span className="font-mono font-semibold text-foreground">{experiment.progress}%</span>
          </div>
          <Progress value={experiment.progress} aria-label="Job search loop progress" />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild size="sm" className="active:scale-[0.98]">
            <Link to={experiment.to}>
              {experiment.action} <ArrowRight className="ml-1.5 h-4 w-4" />
            </Link>
          </Button>
          <Button type="button" size="sm" variant={isTested ? "outline" : "secondary"} onClick={markTested}>
            <CheckCircle2 className="mr-1.5 h-4 w-4" />
            {isTested ? "Keep this evidence" : "Mark test complete"}
          </Button>
          {isTested && (
            <Button type="button" size="sm" variant="ghost" onClick={resetExperiment} className="text-muted-foreground">
              <RotateCcw className="mr-1.5 h-3.5 w-3.5" /> Reset
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

export default JobSearchExperimentCard;

export type { JobSearchExperimentCardProps };

export const __test__ = { weekKey };
