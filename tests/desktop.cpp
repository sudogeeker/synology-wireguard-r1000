// Exercise the official DSM parser as an unprivileged Web account.
#include <dsm/JSConfigParser.h>
#include <iostream>
#include <string>
#include <unistd.h>

int main(int argc, char **argv)
{
    if (geteuid() != 102 || argc != 2)
        return 2;

    SYNO::SDS::JSConfigParser parser("enu", false, false);
    parser.ParsePathFromSynoman();
    const auto apps = parser.GetAppConfig();
    const std::string name = "org.sudogeeker.SynoWG";
    if (std::string(argv[1]) == "missing")
        return apps.isMember(name) ? 1 : 0;

    const auto &app = apps[name];
    const std::string base = "webman/3rdparty/SynoWG";
    const std::string root = "/usr/syno/synoman/";
    if (app["jsBaseURL"].asString() != base || app["jsID"].asString() != name ||
        app["title"].asString() != "SynoWG" || app["type"].asString() != "url" ||
        app["allUsers"].asBool() || app["hidden"].asBool() ||
        app["url"].asString() != "/" + base + "/index.cgi" ||
        access((root + app["url"].asString()).c_str(), X_OK) != 0)
        return 1;

    for (int size : {16, 24, 32, 48, 64, 72, 128, 256}) {
        std::string icon = root + base + "/" + app["icon"].asString();
        auto marker = icon.find("{0}");
        if (marker == std::string::npos)
            return 1;
        icon.replace(marker, 3, std::to_string(size));
        if (access(icon.c_str(), R_OK) != 0)
            return 1;
    }
    std::cout << "DSM JSConfigParser: " << name << ", administrator launcher, CGI and 8 icons readable\n";
}
