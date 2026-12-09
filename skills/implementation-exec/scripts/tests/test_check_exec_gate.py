"""check_exec_gate.py 的全面单元测试与回归样例。

运行: python scripts/tests/test_check_exec_gate.py -v
"""

from __future__ import annotations

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SKILL = HERE.parent.parent
SCRIPT = SKILL / "scripts" / "check_exec_gate.py"


def git(cwd: Path, *args: str) -> None:
    r = subprocess.run(
        ["git", "-C", str(cwd), *args],
        capture_output=True,
        text=True,
        encoding="utf-8",
    )
    if r.returncode != 0:
        raise RuntimeError(f"git {' '.join(args)} failed: {r.stderr}")


def init_repo(root: Path) -> None:
    git(root, "init")
    git(root, "config", "user.email", "test@example.com")
    git(root, "config", "user.name", "Test User")


def run_gate(root: Path, *extra: str):
    cmd = [sys.executable, "-I", str(SCRIPT), "--root", str(root), "--json", *extra]
    r = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8")
    data = json.loads(r.stdout) if r.stdout.strip() else {}
    return r.returncode, data, r.stderr


def write_file(root: Path, rel: str, content: str) -> None:
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(content, encoding="utf-8", newline="\n")


class ProjectDetectionTests(unittest.TestCase):
    def test_unity_precedes_dotnet_even_with_csproj_and_sln(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            write_file(root, "ProjectSettings/ProjectVersion.txt", "m_EditorVersion: 2022.3.62f3\n")
            write_file(root, "Assets/Scripts/App.cs", "public class App {}\n")
            write_file(root, "Packages/manifest.json", "{}\n")
            write_file(root, "Assembly-CSharp.csproj", "<Project />\n")
            write_file(root, "Demo.sln", "")
            write_file(root, ".claude/rules/coding.md", "# coding\n")
            write_file(root, ".claude/rules/unity-coding.md", "# unity\n")
            write_file(root, ".claude/rules/dotnet-coding.md", "# dotnet\n")

            code, data, err = run_gate(root, "--probe-only")
            self.assertEqual(code, 0, err)
            self.assertEqual(data["project"]["types"], ["unity"])
            self.assertEqual(data["project"]["meta"]["unity_version"], "2022.3.62f3")
            self.assertIn(".claude/rules/unity-coding.md", data["discovery"]["applicable_rules"])
            self.assertNotIn(".claude/rules/dotnet-coding.md", data["discovery"]["applicable_rules"])

    def test_nested_dotnet_solution_is_detected_and_filters_rules(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            write_file(root, "sandwich-csharp/sandwich-csharp.sln", "")
            write_file(root, "sandwich-csharp/Sandwich/Sandwich.csproj", "<Project />\n")
            write_file(root, "sandwich-csharp/Directory.Build.props", "<Project />\n")
            write_file(root, ".claude/rules/01-communication.md", "# comm\n")
            write_file(root, ".claude/rules/dotnet-coding.md", "# dotnet\n")
            write_file(root, ".claude/rules/go-coding.md", "# go\n")
            write_file(root, ".claude/rules/unity-coding.md", "# unity\n")

            code, data, err = run_gate(root, "--probe-only")
            self.assertEqual(code, 0, err)
            self.assertEqual(data["project"]["types"], ["dotnet"])
            self.assertTrue(data["toolchain"]["configs"]["Directory.Build.props"])
            rules = data["discovery"]["applicable_rules"]
            self.assertIn(".claude/rules/dotnet-coding.md", rules)
            self.assertNotIn(".claude/rules/go-coding.md", rules)
            self.assertNotIn(".claude/rules/unity-coding.md", rules)

    def test_dotnet_and_go_mixed_repo(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            write_file(root, "Demo.slnx", "<Solution />\n")
            write_file(
                root,
                "Directory.Packages.props",
                "<Project><PropertyGroup><ManagePackageVersionsCentrally>true</ManagePackageVersionsCentrally></PropertyGroup></Project>\n",
            )
            code, data, err = run_gate(root, "--probe-only")
            self.assertEqual(code, 0, err)
            self.assertEqual(data["project"]["types"], ["dotnet", "go"])
            self.assertEqual(data["project"]["meta"]["go_version"], "1.24.0")
            self.assertTrue(data["project"]["meta"]["cpm_enabled"])

    def test_nested_go_module_is_detected(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            write_file(root, "backend/go.mod", "module example.com/b\n\ngo 1.25.0\n")
            code, data, err = run_gate(root, "--probe-only")
            self.assertEqual(code, 0, err)
            self.assertEqual(data["project"]["types"], ["go"])
            self.assertEqual(data["project"]["meta"]["go_version"], "1.25.0")


class GoGateTests(unittest.TestCase):
    def test_go_catches_bare_nolint_missing_reason_skip_and_sleep(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            write_file(root, "pkg/svc.go", "package pkg\n\nfunc Ok() error { return nil }\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(
                root,
                "pkg/svc.go",
                "package pkg\n\nfunc Bad(err error) {\n"
                "\t//nolint\n"
                "\t_ = err\n"
                "\t//nolint:errcheck\n"
                "\t_ = closeMe()\n"
                "\t//nolint:errcheck // fire-and-forget log flush\n"
                "\t_ = closeMe()\n"
                "}\nfunc closeMe() error { return nil }\n",
            )
            write_file(
                root,
                "pkg/svc_test.go",
                "package pkg\nimport (\"testing\"; \"time\")\n"
                "func TestFlaky(t *testing.T) {\n"
                "\tt.Skip(\"flaky\")\n"
                "\ttime.Sleep(time.Second)\n"
                "}\n",
            )

            code, data, err = run_gate(root)
            self.assertEqual(code, 1, err)
            ids = {f["rule_id"] for f in data["scan"]["findings"]}
            self.assertIn("EXEC-GO-001", ids)
            self.assertIn("EXEC-GO-002", ids)
            self.assertIn("EXEC-GO-003", ids)
            self.assertIn("EXEC-GO-004", ids)
            # 裸 //nolint + 缺理由的 //nolint:errcheck = 2 条；带理由的不误报
            nolint_hits = [f for f in data["scan"]["findings"] if f["rule_id"] == "EXEC-GO-001"]
            self.assertEqual(len(nolint_hits), 2)

    def test_go_catches_build_ignore_in_test_and_golangci_disable(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(root, "pkg/hidden_test.go", "//go:build ignore\npackage pkg\n")
            write_file(root, ".golangci.yml", "version: '2'\nlinters:\n  disable:\n    - errcheck\n")

            code, data, err = run_gate(root)
            self.assertEqual(code, 1, err)
            ids = {f["rule_id"] for f in data["scan"]["findings"]}
            self.assertIn("EXEC-GO-005", ids)
            self.assertIn("EXEC-GO-006", ids)

    def test_go_generated_files_are_skipped_and_warn_exemption_works(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(root, "pkg/model.pb.go", "package pkg\n//nolint\nfunc X(err error) { _ = err }\n")
            write_file(
                root,
                "pkg/rate_test.go",
                "package pkg\nimport (\"testing\"; \"time\")\n"
                "func TestRate(t *testing.T) {\n"
                "\t// exec-gate-ignore: EXEC-GO-003 real rate-limiter integration window test\n"
                "\ttime.Sleep(10 * time.Millisecond)\n"
                "}\n",
            )
            code, data, err = run_gate(root)
            self.assertEqual(code, 0, err)
            self.assertEqual(data["scan"]["error_count"], 0)
            self.assertEqual(data["scan"]["warn_count"], 0)

    def test_go_diff_range_mode(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "c1")

            write_file(root, "pkg/a_test.go", "package pkg\nimport \"testing\"\nfunc TestA(t *testing.T) { t.Skip(\"x\") }\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "c2")

            code, data, err = run_gate(root, "--diff-range", "HEAD~1..HEAD")
            self.assertEqual(code, 1, err)
            self.assertEqual(data["scan"]["scope"], "HEAD~1..HEAD")
            self.assertEqual(data["scan"]["error_count"], 1)

    def test_clean_go_change_passes(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "go.mod", "module example.com/demo\n\ngo 1.24.0\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(
                root,
                "pkg/clean.go",
                "package pkg\n\nimport \"fmt\"\n\n"
                "func Parse(items []string) error {\n"
                "\tfor _, it := range items {\n"
                "\t\tif it == \"\" { return fmt.Errorf(\"empty item\") }\n"
                "\t}\n"
                "\treturn nil\n"
                "}\n",
            )
            code, data, err = run_gate(root)
            self.assertEqual(code, 0, err)
            self.assertEqual(data["scan"]["error_count"], 0)
            self.assertEqual(data["scan"]["warn_count"], 0)


class DotNetAndUnityGateTests(unittest.TestCase):
    def test_dotnet_catches_skip_empty_catch_blocking_async_nowarn_and_cpm_bypass(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "Demo.slnx", "<Solution />\n")
            write_file(
                root,
                "Directory.Packages.props",
                "<Project><PropertyGroup><ManagePackageVersionsCentrally>true</ManagePackageVersionsCentrally></PropertyGroup></Project>\n",
            )
            write_file(root, "src/App.csproj", "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(
                root,
                "src/App.csproj",
                "<Project Sdk=\"Microsoft.NET.Sdk\">\n"
                "  <PropertyGroup><NoWarn>CS8618</NoWarn><TreatWarningsAsErrors>false</TreatWarningsAsErrors></PropertyGroup>\n"
                "  <ItemGroup><PackageReference Include=\"Foo\" Version=\"1.0.0\" /></ItemGroup>\n"
                "</Project>\n",
            )
            write_file(
                root,
                "src/Worker.cs",
                "using System;\npublic sealed class Worker {\n"
                "  public void Run() {\n"
                "    var x = FetchAsync().Result;\n"
                "    var y = Foo().GetAwaiter().GetResult();\n"
                "    try { } catch (Exception) { }\n"
                "  }\n"
                "}\n",
            )
            write_file(
                root,
                "tests/WorkerTests.cs",
                "public class WorkerTests {\n"
                "  [Fact(Skip = \"flaky\")]\n"
                "  public async Task T1() { await Task.Delay(500); }\n"
                "#if false\n"
                "  public void Hidden() {}\n"
                "#endif\n"
                "}\n",
            )

            code, data, err = run_gate(root)
            self.assertEqual(code, 1, err)
            ids = {f["rule_id"] for f in data["scan"]["findings"]}
            self.assertIn("EXEC-CS-001", ids)
            self.assertIn("EXEC-CS-002", ids)
            self.assertIn("EXEC-CS-004", ids)
            self.assertIn("EXEC-CS-005", ids)
            self.assertIn("EXEC-CS-006", ids)

    def test_dotnet_catches_multiline_and_comment_only_empty_catch(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "Demo.sln", "")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(
                root,
                "src/Swallow.cs",
                "using System;\npublic sealed class Swallow {\n"
                "  public void A() {\n"
                "    try { }\n"
                "    catch (Exception)\n"
                "    {\n"
                "      // ignore\n"
                "    }\n"
                "  }\n"
                "}\n",
            )
            code, data, err = run_gate(root)
            self.assertEqual(code, 1, err)
            self.assertTrue(any(f["rule_id"] == "EXEC-CS-002" for f in data["scan"]["findings"]))

    def test_dotnet_pragma_warn_and_exemption(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "Demo.sln", "")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(
                root,
                "src/P.cs",
                "#pragma warning disable CS0618\n"
                "// exec-gate-ignore: EXEC-CS-003 legacy interop requires obsolete api\n"
                "#pragma warning disable CS0612\n"
                "public sealed class P {}\n",
            )
            code, data, err = run_gate(root)
            self.assertEqual(code, 0, err)
            hits = [f for f in data["scan"]["findings"] if f["rule_id"] == "EXEC-CS-003"]
            self.assertEqual(len(hits), 1)

    def test_unity_meta_pairing_init_scene_vendor_skip_and_editor_vs_runtime_log(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            init_repo(root)
            write_file(root, "ProjectSettings/ProjectVersion.txt", "m_EditorVersion: 2022.3.62f3\n")
            write_file(root, "Packages/manifest.json", "{}\n")
            write_file(root, "Assets/Scripts/Keep.cs", "public class Keep {}\n")
            write_file(root, "Assets/Scripts/Keep.cs.meta", "guid: 123\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(root, "Assets/Scripts/NoMeta.cs", "public class NoMeta { void F(){ Debug.Log(\"hi\"); } }\n")
            write_file(root, "Assets/Editor/Ed.cs", "public class Ed { void F(){ Debug.Log(\"ok\"); } }\n")
            write_file(root, "Assets/Editor/Ed.cs.meta", "guid: 456\n")
            write_file(root, "Assets/Scripts/Orphan.cs.meta", "guid: 789\n")
            write_file(root, "Assets/InitTestScene123.unity", "%YAML 1.1\n")
            write_file(root, "Packages/demo/Editor/3rds/Lib.cs", "class L { void F(){ try{} catch{} } }\n")

            code, data, err = run_gate(root)
            self.assertEqual(code, 1, err)
            findings = data["scan"]["findings"]
            ids = {f["rule_id"] for f in findings}
            self.assertIn("EXEC-UNITY-001", ids)
            self.assertIn("EXEC-UNITY-002", ids)
            self.assertIn("EXEC-UNITY-003", ids)
            self.assertNotIn("EXEC-CS-002", ids)
            # Editor Debug.Log 不触发 EXEC-UNITY-002，仅 Runtime NoMeta.cs 触发
            log_hits = [f for f in findings if f["rule_id"] == "EXEC-UNITY-002"]
            self.assertEqual(len(log_hits), 1)
            self.assertEqual(log_hits[0]["path"], "Assets/Scripts/NoMeta.cs")
            # 缺 meta + 孤立 meta = 2 条 EXEC-UNITY-001
            meta_hits = [f for f in findings if f["rule_id"] == "EXEC-UNITY-001"]
            self.assertEqual(len(meta_hits), 2)


if __name__ == "__main__":
    unittest.main()
