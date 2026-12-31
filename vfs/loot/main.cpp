// sml-loot.exe — a thin sidecar that drives libloot to sort a plugin set, so the
// Skyrim Mod Loader can offer an in-app "Sort" with no LOOT window. It is built
// with MSVC (matching the prebuilt libloot.dll's ABI) and called by the Go app.
//
// Protocol is line-based UTF-8 to avoid a JSON dependency and command-line length
// limits. Input on stdin, one directive per line, fields tab-separated:
//
//   GAME\t<game root dir>            (dir containing SkyrimSE.exe)
//   LOCAL\t<%LOCALAPPDATA%\Skyrim Special Edition>
//   MASTERLIST\t<path>              (optional)
//   PRELUDE\t<path>                 (optional; requires MASTERLIST)
//   USERLIST\t<path>                (optional)
//   PLUGIN\t<filename>\t<absolute path>   (repeated, in current load order)
//
// Output on stdout:
//   ORDER\t<filename>   (one per plugin, in sorted order)
//   MSG\t<text>         (warnings worth surfacing)
//   ERROR\t<text>       (fatal; process also exits non-zero)

#include <algorithm>
#include <cstdio>
#include <io.h>
#include <fcntl.h>
#include <iostream>
#include <set>
#include <string>
#include <vector>

#include <windows.h>

#include "loot/api.h"

namespace {

// utf8ToWide converts a UTF-8 byte string to a wide string so std::filesystem
// paths round-trip non-ASCII characters (a narrow std::string would be treated
// as the legacy ANSI codepage by MSVC's std::filesystem).
std::wstring utf8ToWide(const std::string& s) {
  if (s.empty()) return std::wstring();
  int n = MultiByteToWideChar(CP_UTF8, 0, s.data(), (int)s.size(), nullptr, 0);
  std::wstring w(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, s.data(), (int)s.size(), w.data(), n);
  return w;
}

std::filesystem::path toPath(const std::string& utf8) {
  return std::filesystem::path(utf8ToWide(utf8));
}

std::vector<std::string> splitTabs(const std::string& line) {
  std::vector<std::string> out;
  size_t start = 0;
  while (true) {
    size_t tab = line.find('\t', start);
    if (tab == std::string::npos) {
      out.push_back(line.substr(start));
      break;
    }
    out.push_back(line.substr(start, tab - start));
    start = tab + 1;
  }
  return out;
}

void emit(const char* tag, const std::string& text) {
  std::string line = tag;
  line += '\t';
  line += text;
  line += '\n';
  fwrite(line.data(), 1, line.size(), stdout);
}

std::string toLower(std::string s) {
  std::transform(s.begin(), s.end(), s.begin(),
                 [](unsigned char c) { return (char)std::tolower(c); });
  return s;
}

// sanitize flattens tabs/newlines to spaces so free-form masterlist text can't
// break the tab/newline line protocol.
std::string sanitize(std::string s) {
  for (char& c : s) {
    if (c == '\t' || c == '\n' || c == '\r') c = ' ';
  }
  return s;
}

// emitReq reports an unsatisfied requirement: REQ\t<neededBy>\t<name>\t<detail>.
void emitReq(const std::string& neededBy, const std::string& name,
            const std::string& detail) {
  std::string line = "REQ\t" + neededBy + "\t" + sanitize(name) + "\t" +
                     sanitize(detail) + "\n";
  fwrite(line.data(), 1, line.size(), stdout);
}

}  // namespace

int main() {
  // stdin/stdout are raw UTF-8 bytes; keep them binary so CRLF translation and
  // codepage conversion don't corrupt paths or plugin names.
  _setmode(_fileno(stdin), _O_BINARY);
  _setmode(_fileno(stdout), _O_BINARY);

  std::string gamePath, localPath, masterlist, prelude, userlist;
  std::vector<std::string> names;          // filenames in current order
  std::vector<std::filesystem::path> paths;  // matching absolute paths

  std::string line;
  while (std::getline(std::cin, line)) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    if (line.empty()) continue;
    auto f = splitTabs(line);
    const std::string& tag = f[0];
    if (tag == "GAME" && f.size() >= 2) gamePath = f[1];
    else if (tag == "LOCAL" && f.size() >= 2) localPath = f[1];
    else if (tag == "MASTERLIST" && f.size() >= 2) masterlist = f[1];
    else if (tag == "PRELUDE" && f.size() >= 2) prelude = f[1];
    else if (tag == "USERLIST" && f.size() >= 2) userlist = f[1];
    else if (tag == "PLUGIN" && f.size() >= 3) {
      names.push_back(f[1]);
      paths.push_back(toPath(f[2]));
    }
  }

  if (gamePath.empty()) {
    emit("ERROR", "no GAME path supplied");
    return 1;
  }
  if (names.empty()) {
    emit("ERROR", "no plugins supplied");
    return 1;
  }

  // Surface libloot's own warnings/errors to the caller.
  loot::SetLoggingCallback([](loot::LogLevel level, std::string_view msg) {
    if (level >= loot::LogLevel::warning) emit("MSG", std::string(msg));
  });

  try {
    auto game = loot::CreateGameHandle(loot::GameType::tes5se, toPath(gamePath),
                                       toPath(localPath));

    if (!masterlist.empty()) {
      auto& db = game->GetDatabase();
      if (!prelude.empty())
        db.LoadMasterlistWithPrelude(toPath(masterlist), toPath(prelude));
      else
        db.LoadMasterlist(toPath(masterlist));
      if (!userlist.empty()) db.LoadUserlist(toPath(userlist));
    }

    // Best-effort: refresh on-disk load order state; sorting still works from
    // the explicitly loaded plugins if this can't be read.
    try {
      game->LoadCurrentLoadOrderState();
    } catch (const std::exception& e) {
      emit("MSG", std::string("load order state: ") + e.what());
    }

    game->LoadPlugins(paths, false /* full records, needed for overlap rules */);
    std::vector<std::string> sorted = game->SortPlugins(names);

    for (const auto& n : sorted) emit("ORDER", n);

    // With the masterlist loaded, report each plugin's required files that we
    // don't have, so the app can offer to download them. The requirement's
    // display name / detail is CommonMark and usually carries a Nexus URL.
    if (!masterlist.empty()) {
      try {
        std::set<std::string> have;
        for (const auto& n : names) have.insert(toLower(n));

        auto& db = game->GetDatabase();
        for (const auto& n : names) {
          auto md = db.GetPluginMetadata(n, true /*user*/, true /*evaluate*/);
          if (!md) continue;
          for (const auto& req : md->GetRequirements()) {
            std::string reqName = static_cast<std::string>(req.GetName());
            if (reqName.empty() || have.count(toLower(reqName))) continue;

            std::string detail = req.GetDisplayName();
            for (const auto& mc : req.GetDetail()) {
              std::string t = mc.GetText();
              if (!t.empty()) {
                if (!detail.empty()) detail += " — ";
                detail += t;
                break;
              }
            }
            emitReq(n, reqName, detail);
          }
        }
      } catch (const std::exception& e) {
        emit("MSG", std::string("requirements: ") + e.what());
      }
    }
    return 0;
  } catch (const std::exception& e) {
    emit("ERROR", e.what());
    return 1;
  }
}
