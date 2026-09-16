import { Navigate, useLocation } from "react-router-dom";
import { Loader2 } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { getProfile } from "@/api";
import { useAuth } from "@/contexts/AuthContext";

export function FocusedTargetRoute({ children }: { children: React.ReactNode }) {
  const { user, isLoading: authLoading } = useAuth();
  const location = useLocation();
  const { data: profile, isLoading } = useQuery({ queryKey: ["focused-profile"], queryFn: getProfile, enabled: Boolean(user) });
  if (authLoading || isLoading) return <div className="min-h-screen flex items-center justify-center"><Loader2 className="w-8 h-8 animate-spin text-primary" /></div>;
  if (!user) return <Navigate to="/auth" state={{ from: location }} replace />;
  const local = (() => { try { return JSON.parse(localStorage.getItem("tayari_onboarding") || localStorage.getItem("tayari_onboarding_draft") || "{}"); } catch { return {}; } })();
  const ready = Boolean((profile?.target_role || local.targetRole) && (profile?.target_seniority || local.targetSeniority) && (profile?.target_geography || local.targetGeography));
  if (!ready) return <Navigate to="/onboarding" state={{ from: location }} replace />;
  return <>{children}</>;
}
