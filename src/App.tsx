import { Toaster } from "@/components/ui/toaster";
import { Toaster as Sonner } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter, Routes, Route, Navigate, useNavigate } from "react-router-dom";
import { RouteAnalytics } from "@/components/analytics/RouteAnalytics";
import { AuthProvider } from "@/contexts/AuthContext";
import { ProtectedRoute } from "@/components/ProtectedRoute";
import { FocusedTargetRoute } from "@/components/FocusedTargetRoute";
import { PageTransition } from "@/components/layout/PageTransition";
import { features } from "@/config/features";
import { ScrollToTop } from "@/components/ui/ScrollToTop";
import { ScrollToTopHandler } from "@/components/layout/ScrollToTopHandler";
import { AutomationProvider } from "@/contexts/AutomationContext";
import { ActivityDrawer } from "@/components/automation/ActivityDrawer";
import { useMigrateAutomationRuns } from "@/hooks/useMigrateAutomationRuns";
import { RouteErrorBoundary } from "@/components/RouteErrorBoundary";
import { LoadingFallback } from "@/components/LoadingFallback";

import { lazy, Suspense, useEffect } from 'react';
const Index = lazy(() => import('./pages/Index'));

const Onboarding = lazy(() => import('./pages/Onboarding'));
const Auth = lazy(() => import('./pages/Auth'));
const Dashboard = lazy(() => import('./pages/Dashboard'));
const Pipeline = lazy(() => import('./pages/Pipeline'));
const Outcomes = lazy(() => import('./pages/Outcomes'));
const Credits = lazy(() => import('./pages/Credits'));
const Checkout = lazy(() => import('./pages/Checkout'));
const PetInsights = lazy(() => import('./pages/PetInsights'));
const RouteInsights = lazy(() => import('./pages/RouteInsights'));

const Settings = lazy(() => import('./pages/Settings'));
const ResumeUpload = lazy(() => import('./pages/ResumeUpload'));
const ResumeResults = lazy(() => import('./pages/ResumeResults'));
const ResumeTemplates = lazy(() => import('./pages/ResumeTemplates'));
const InterviewBoard = lazy(() => import('./pages/InterviewBoard'));
const InterviewExperiences = lazy(() => import('./pages/InterviewExperiences'));
const CodingPractice = lazy(() => import('./pages/CodingPractice'));
const JobSearch = lazy(() => import('./pages/JobSearch'));
const AutoPilot = lazy(() => import('./pages/AutoPilot'));
const CareerIntelligence = lazy(() => import('./pages/CareerIntelligence'));
const FAQ = lazy(() => import('./pages/FAQ'));
const Contact = lazy(() => import('./pages/Contact'));
const Terms = lazy(() => import('./pages/Terms'));
const Privacy = lazy(() => import('./pages/Privacy'));
const Pricing = lazy(() => import('./pages/Pricing'));
const About = lazy(() => import('./pages/About'));
const Methodology = lazy(() => import('./pages/Methodology'));
const Careers = lazy(() => import('./pages/Careers'));
const Blog = lazy(() => import('./pages/Blog'));
const BlogPost = lazy(() => import('./pages/BlogPost'));
const Help = lazy(() => import('./pages/Help'));
const ForgotPassword = lazy(() => import('./pages/ForgotPassword'));
const ResetPassword = lazy(() => import('./pages/ResetPassword'));
const AuthCallback = lazy(() => import('./pages/AuthCallback'));
const Profile = lazy(() => import('./pages/Profile'));
const CoverLetter = lazy(() => import('./pages/CoverLetter'));
const CommunicationHub = lazy(() => import('./pages/CommunicationHub'));
const InterviewPrep = lazy(() => import('./pages/InterviewPrep'));
const ExtensionOnboarding = lazy(() => import('./pages/ExtensionOnboarding'));
const ReviewQueue = lazy(() => import('./pages/ReviewQueue'));
const PredictiveAnalytics = lazy(() => import('./pages/PredictiveAnalytics'));
const AdvisorDashboard = lazy(() => import('./pages/AdvisorDashboard'));
const AgentPanel = lazy(() => import('./pages/AgentPanel'));
const APIKeys = lazy(() => import('./pages/APIKeys'));
const ResumeGraph = lazy(() => import('./pages/ResumeGraph'));
const OAuthConsent = lazy(() => import('./pages/OAuthConsent'));
const FreeAtsScan = lazy(() => import('./pages/FreeAtsScan'));
const ResumeScore = lazy(() => import('./pages/ResumeScore'));
const JobMatch = lazy(() => import('./pages/JobMatch'));
const RoleLanding = lazy(() => import('./pages/RoleLanding'));
const CompareTool = lazy(() => import('./pages/CompareTool'));

const CareerOpsDashboard = lazy(() => import('./pages/CareerOpsDashboard'));
const LinkedInImport = lazy(() => import('./pages/LinkedInImport'));
const InterviewVoiceCoach = lazy(() => import('./pages/InterviewVoiceCoach'));
const NegotiationCopilot = lazy(() => import('./pages/NegotiationCopilot'));
const CompanyRadar = lazy(() => import('./pages/CompanyRadar'));
const SkillGapRadar = lazy(() => import('./pages/SkillGapRadar'));
const PortfolioGenerator = lazy(() => import('./pages/PortfolioGenerator'));
const RecruiterOutreach = lazy(() => import('./pages/RecruiterOutreach'));
const Networking = lazy(() => import('./pages/Networking'));
const AgentQuestions = lazy(() => import('./pages/AgentQuestions'));
const ApplyAgent = lazy(() => import('./pages/ApplyAgent'));


const ApplicationAnalytics = lazy(() => import('./pages/ApplicationAnalytics'));
const PrivacyReadiness = lazy(() => import('./pages/PrivacyReadiness'));
const OneShotPipeline = lazy(() => import('./pages/OneShotPipeline'));
const TypstResumeStudio = lazy(() => import('./pages/TypstResumeStudio'));
const CandidateAnswerBank = lazy(() => import('./pages/CandidateAnswerBank'));
const AgentReachHub = lazy(() => import('./pages/AgentReachHub'));
const LandingPage = lazy(() => import('./pages/Landing'));
const Downloads = lazy(() => import('./pages/Downloads'));
const Omnisave = lazy(() => import('./pages/Omnisave'));
const TayariComputerControlRoom = lazy(() => import('./components/TayariComputerControlRoom'));
const DesktopAgent = lazy(() => import('./pages/DesktopAgent'));
const TaskControlRoom = lazy(() => import('./pages/TaskControlRoom'));
const AutomationWorkspace = lazy(() => import('./pages/AutomationWorkspace'));
const NotFound = lazy(() => import('./pages/NotFound'));

const queryClient = new QueryClient();
const DesktopTaskDeepLinkBridge = () => {
  const navigate = useNavigate();
  useEffect(() => window.tayariDesktop?.onTaskDeepLink((path) => {
    if (/^\/desktop\/tasks\/[0-9a-f-]{36}$/i.test(path)) navigate(path);
  }), [navigate]);
  return null;
};

// ponytail: one-time localStorage→server migration flag guard (M4 §6).
// Null-rendering component so the hook runs inside the provider tree.
const MigrationRunner = () => {
  useMigrateAutomationRuns();
  return null;
};

const App = () => (
  <QueryClientProvider client={queryClient}>
    <AuthProvider>
      <AutomationProvider>
      <MigrationRunner />
      <TooltipProvider>
        <Toaster />
        <Sonner />
        <ScrollToTop />
        <ActivityDrawer />
        <BrowserRouter>
          <ScrollToTopHandler />
          <DesktopTaskDeepLinkBridge />
          <RouteAnalytics />
          <PageTransition>
          <Suspense fallback={<LoadingFallback />}>
            <RouteErrorBoundary>
              <Routes>
              {/* Public Routes */}
              <Route path="/" element={<Index />} />
              <Route path="/landing" element={<LandingPage />} />
              <Route path="/downloads" element={<Downloads />} />
              <Route path="/omnisave" element={<Omnisave />} />
              {features.computerControl ? (
                <>
                  <Route path="/control-room" element={<ProtectedRoute><TayariComputerControlRoom /></ProtectedRoute>} />
                  <Route path="/control-room/tasks/:taskId" element={<ProtectedRoute><TaskControlRoom /></ProtectedRoute>} />
                </>
              ) : (
                <>
                  <Route path="/control-room" element={<Navigate to="/resume" replace />} />
                  <Route path="/control-room/*" element={<Navigate to="/resume" replace />} />
                </>
              )}
              {features.desktopAgent ? (
                <>
                  <Route path="/desktop" element={<ProtectedRoute><DesktopAgent /></ProtectedRoute>} />
                  <Route path="/desktop/tasks/:taskId" element={<ProtectedRoute><TaskControlRoom /></ProtectedRoute>} />
                </>
              ) : (
                <>
                  <Route path="/desktop" element={<Navigate to="/resume" replace />} />
                  <Route path="/desktop/*" element={<Navigate to="/resume" replace />} />
                </>
              )}
              {features.taskWorkspace && (
                <>
                  <Route path="/tay" element={<ProtectedRoute><DesktopAgent /></ProtectedRoute>} />
                  <Route path="/tay/tasks/:taskId" element={<ProtectedRoute><TaskControlRoom /></ProtectedRoute>} />
                </>
              )}
              {features.oneShotPipeline && (
                <Route path="/one-shot" element={<ProtectedRoute><OneShotPipeline /></ProtectedRoute>} />
              )}
              <Route path="/auth" element={<Auth />} />
              <Route path="/onboarding" element={<Onboarding />} />
              <Route path="/free-scan" element={<FreeAtsScan />} />
              <Route path="/free-ats-scan" element={<Navigate to="/free-scan" replace />} />
              <Route path="/resume-score" element={<ResumeScore />} />
              <Route path="/job-match" element={<JobMatch />} />
              <Route path="/roles" element={<RoleLanding />} />
              <Route path="/roles/:slug" element={<RoleLanding />} />
              <Route path="/compare" element={<CompareTool />} />
              <Route path="/compare/:tool" element={<CompareTool />} />
              {/* Legacy / commonly guessed URLs that used to 404 */}
              <Route path="/resume-optimizer" element={<Navigate to="/resume" replace />} />
              <Route path="/interview-prep" element={<Navigate to="/interview/prep" replace />} />
              <Route path="/job-search-autopilot" element={<Navigate to="/jobs/autopilot" replace />} />
              <Route path="/faq" element={<FAQ />} />
              <Route path="/contact" element={<Contact />} />
              <Route path="/terms" element={<Terms />} />
              <Route path="/privacy" element={<Privacy />} />
              <Route path="/forgot-password" element={<ForgotPassword />} />
              <Route path="/reset-password" element={<ResetPassword />} />
              <Route path="/auth/callback" element={<AuthCallback />} />
              <Route path="/.lovable/oauth/consent" element={<OAuthConsent />} />
              <Route path="/resume-graph" element={<ProtectedRoute><ResumeGraph /></ProtectedRoute>} />
              <Route path="/interview" element={<ProtectedRoute><InterviewBoard /></ProtectedRoute>} />
              <Route path="/interview/kanban" element={<ProtectedRoute><InterviewBoard /></ProtectedRoute>} />
              <Route path="/applications" element={<ProtectedRoute><InterviewBoard /></ProtectedRoute>} />
              {features.interviewPrep ? (
                <>
                  <Route path="/interview/experiences" element={<ProtectedRoute><InterviewExperiences /></ProtectedRoute>} />
                  <Route path="/interview/coding" element={<ProtectedRoute><CodingPractice /></ProtectedRoute>} />
                </>
              ) : (
                <>
                  <Route path="/interview/experiences" element={<Navigate to="/resume" replace />} />
                  <Route path="/interview/coding" element={<Navigate to="/resume" replace />} />
                </>
              )}

              {/* Conditionally Rendered Routes */}
              {/* ponytail: CareerRoadmap.tsx duplicated CareerIntelligence.tsx's
                  skills-gap/salary/learning trio (identical getSkillsGap/
                  getSalaryBenchmark/getLearningPath calls) — its one unique
                  feature, ScenarioPlanner, is now a tab on that page instead.
                  Redirect, not 404, for existing bookmarks/links. */}
              {features.careerRoadmap && (
                <Route path="/roadmap" element={<Navigate to="/career-intelligence" replace />} />
              )}
              {features.jobSearch && (
                <>
                  <Route path="/jobs" element={<JobSearch />} />
                  <Route path="/job-search" element={<JobSearch />} />
                  <Route path="/jobs/autopilot" element={<ProtectedRoute><AutoPilot /></ProtectedRoute>} />
                </>
              )}
              {features.pricing && (
                <Route path="/pricing" element={<Pricing />} />
              )}
              {/* ponytail: methodology is a trust page — always available, no flag */}
              <Route path="/methodology" element={<Methodology />} />
              {features.careers && (
                <Route path="/careers" element={<Careers />} />
              )}
              {(features.careerIntelligence || features.careerOps) && (
                <>
                  <Route path="/career-intelligence" element={<ProtectedRoute><CareerIntelligence /></ProtectedRoute>} />
                  <Route path="/career-roadmap" element={<ProtectedRoute><CareerIntelligence /></ProtectedRoute>} />
                </>
              )}
              {features.blog && (
                <>
                  <Route path="/blog" element={<Blog />} />
                  <Route path="/blog/:slug" element={<BlogPost />} />
                </>
              )}
              {features.help && (
                <Route path="/help" element={<Help />} />
              )}

              {/* Redirects for disabled routes in Production */}
              {!features.careerRoadmap && (
                <Route path="/roadmap" element={<Navigate to="/resume" replace />} />
              )}
              {!features.jobSearch && (
                <>
                  <Route path="/jobs" element={<Navigate to="/resume" replace />} />
                  <Route path="/jobs/*" element={<Navigate to="/resume" replace />} />
                </>
              )}
              {!features.oneShotPipeline && (
                <Route path="/one-shot" element={<Navigate to="/" replace />} />
              )}
              {!features.pricing && (
                <Route path="/pricing" element={<Navigate to="/" replace />} />
              )}

              <Route path="/about" element={<About />} />

              {/* Protected Routes */}
              {features.automationControl ? (
                <Route path="/automations" element={<ProtectedRoute><AutomationWorkspace /></ProtectedRoute>} />
              ) : (
                <>
                  <Route path="/automations" element={<Navigate to="/resume" replace />} />
                  <Route path="/automations/*" element={<Navigate to="/resume" replace />} />
                </>
              )}
              <Route
                path="/dashboard"
                element={
	                  <ProtectedRoute>
	                    <FocusedTargetRoute><Dashboard /></FocusedTargetRoute>
	                  </ProtectedRoute>
                }
              />
              <Route
                path="/pipeline"
                element={
                  <ProtectedRoute>
                    <Pipeline />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/credits"
                element={
                  <ProtectedRoute>
                    <Credits />
                  </ProtectedRoute>
                }
              />
              <Route path="/checkout" element={<Checkout />} />
              <Route
                path="/outcomes"
                element={
                  <ProtectedRoute>
                    <Outcomes />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/companion-insights"
                element={
                  <ProtectedRoute>
                    <PetInsights />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/admin/analytics"
                element={
                  <ProtectedRoute>
                    <RouteInsights />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/analytics"
                element={
                  <ProtectedRoute>
                    <PredictiveAnalytics />
                  </ProtectedRoute>
                }
              />

              <Route
                path="/settings"
                element={
                  <ProtectedRoute>
                    <Settings />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/api-keys"
                element={
                  <ProtectedRoute>
                    <APIKeys />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/linkedin-import"
                element={
                  <ProtectedRoute>
                    <LinkedInImport />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/profile"
                element={
                  <ProtectedRoute>
                    <Profile />
                  </ProtectedRoute>
                }
              />
              {/* ponytail: Knowledge Hub and OmniSave are the same feature —
                  same backend (/v1/saves, /v1/saves/import; see dashboard.ts's
                  own comments), same "save a link, AI tags/summarizes it"
                  purpose. KnowledgeHub.tsx was a simpler, partially-broken
                  duplicate frontend (its "note" field is captured in form
                  state but never sent to the backend) left behind while
                  OmniSave was built out with the extension, career graph,
                  and CDC sync this session verified end-to-end. Redirecting
                  rather than 404ing keeps old bookmarks/links working. */}
              <Route path="/knowledge-hub" element={<Navigate to="/omnisave" replace />} />
              <Route path="/resume" element={<ResumeUpload />} />
              <Route
                path="/resume/results"
                element={
                  <ProtectedRoute>
                    <ResumeResults />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/typst-studio"
                element={
                  <ProtectedRoute>
                    <TypstResumeStudio />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/answer-bank"
                element={
                  <ProtectedRoute>
                    <CandidateAnswerBank />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/agent-reach"
                element={
                  <ProtectedRoute>
                    <AgentReachHub />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/resume/templates"
                element={
                  <ProtectedRoute>
                    <ResumeTemplates />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/cover-letter"
                element={
                  <ProtectedRoute>
                    <CoverLetter />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/communication"
                element={
                  <ProtectedRoute>
                    <CommunicationHub />
                  </ProtectedRoute>
                }
              />
              {features.interviewPrep ? (
                <Route
                  path="/interview/prep"
                  element={
                    <ProtectedRoute>
                      <InterviewPrep />
                    </ProtectedRoute>
                  }
                />
              ) : (
                <Route path="/interview/prep" element={<Navigate to="/resume" replace />} />
              )}
              {features.voiceCoach && (
                <Route
                  path="/interview/voice-coach"
                  element={
                    <ProtectedRoute>
                      <InterviewVoiceCoach />
                    </ProtectedRoute>
                  }
                />
              )}
              {!features.voiceCoach && (
                <Route path="/interview/voice-coach" element={<Navigate to="/interview/prep" replace />} />
              )}
              <Route
                path="/negotiation"
                element={
                  <ProtectedRoute>
                    <NegotiationCopilot />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/radar"
                element={
                  <ProtectedRoute>
                    <CompanyRadar />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/skill-gap-radar"
                element={
                  <ProtectedRoute>
                    <SkillGapRadar />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/portfolio"
                element={
                  <ProtectedRoute>
                    <PortfolioGenerator />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/outreach"
                element={
                  <ProtectedRoute>
                    <RecruiterOutreach />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/networking"
                element={
                  <ProtectedRoute>
                    <Networking />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/questions"
                element={
                  <ProtectedRoute>
                    <AgentQuestions />
                  </ProtectedRoute>
                }
              />
              {features.applyAgent ? (
                <Route
                  path="/apply-agent"
                  element={
                    <ProtectedRoute>
                      <ApplyAgent />
                    </ProtectedRoute>
                  }
                />
              ) : (
                <Route path="/apply-agent" element={<Navigate to="/jobs" replace />} />
              )}




              <Route
                path="/analytics-funnel"
                element={
                  <ProtectedRoute>
                    <ApplicationAnalytics />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/privacy-diagnostics"
                element={
                  <ProtectedRoute>
                    <PrivacyReadiness />
                  </ProtectedRoute>
                }
              />
              <Route path="/extension-onboarding" element={<ExtensionOnboarding />} />
              <Route
                path="/review-queue"
                element={
                  <ProtectedRoute>
                    <ReviewQueue />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/agents"
                element={
                  <ProtectedRoute>
                    <AgentPanel />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/advisor"
                element={
                  <ProtectedRoute>
                    <AdvisorDashboard />
                  </ProtectedRoute>
                }
              />
              <Route
                path="/career-ops"
                element={
                  <ProtectedRoute>
                    <CareerOpsDashboard />
                  </ProtectedRoute>
                }
              />

              {/* Catch-all */}
              <Route path="*" element={<NotFound />} />
            </Routes>
            </RouteErrorBoundary>
          </Suspense>
          </PageTransition>
        </BrowserRouter>
      </TooltipProvider>
      </AutomationProvider>
    </AuthProvider>
  </QueryClientProvider>
);

export default App;
