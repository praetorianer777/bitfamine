import type { ReactNode } from "react";
import { BrowserRouter, Navigate, Route, Routes, useLocation } from "react-router";
import { Layout } from "./components/Layout";
import { Loading } from "./components/ui";
import { AdminInvites } from "./pages/AdminInvites";
import { AdminLLM } from "./pages/AdminLLM";
import { AdminRounds } from "./pages/AdminRounds";
import { Home } from "./pages/Home";
import { Login } from "./pages/Login";
import { NotFound } from "./pages/NotFound";
import { Register } from "./pages/Register";
import { Results } from "./pages/Results";
import { Round } from "./pages/Round";
import { useSession } from "./session";

function RequireAccount({ admin, children }: { admin?: boolean; children: ReactNode }) {
  const { account, loading } = useSession();
  const location = useLocation();
  if (loading) return <Loading />;
  if (!account) return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  if (admin && !account.is_admin) return <NotFound />;
  return children;
}

export function App() {
  const { loading } = useSession();
  return (
    <BrowserRouter>
      <Routes>
        <Route element={<Layout />}>
          <Route path="/login" element={loading ? <Loading /> : <Login />} />
          <Route path="/invite/:token" element={<Register />} />
          <Route
            path="/"
            element={
              <RequireAccount>
                <Home />
              </RequireAccount>
            }
          />
          <Route
            path="/round/:id"
            element={
              <RequireAccount>
                <Round />
              </RequireAccount>
            }
          />
          <Route
            path="/round/:id/results"
            element={
              <RequireAccount>
                <Results />
              </RequireAccount>
            }
          />
          <Route
            path="/admin/rounds"
            element={
              <RequireAccount admin>
                <AdminRounds />
              </RequireAccount>
            }
          />
          <Route
            path="/admin/llm"
            element={
              <RequireAccount admin>
                <AdminLLM />
              </RequireAccount>
            }
          />
          <Route
            path="/admin/invites"
            element={
              <RequireAccount admin>
                <AdminInvites />
              </RequireAccount>
            }
          />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
