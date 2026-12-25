// Read the effective DSM application privilege via the DSM 7 SDK, including IP policy.
// Both the package CGI and the separately installed helper run this check unprivileged.
#include <grp.h>
#include <limits.h>
#include <pwd.h>
#include <synosdk/appprivilege.h>
#include <synosdk/group.h>
#include <unistd.h>

static int check_policy(uid_t uid, gid_t *groups, int count, const char *address)
{
    static const char application[] = "org.sudogeeker.SynoWG";
    BOOL allowed = FALSE;

    // With no rules at all, DSM's allUsers=false default is administrators only.
    // Once a policy exists, leave all user, group and address checks to DSM.
    PSLIBCDLIST rules = SLIBAppPrivDListAlloc();
    if (!rules)
        return 2;
    int rc = SLIBAppPrivRuleListByApp(application, rules);
    unsigned int entries = rules->count;
    SLIBCDListFree(rules);
    if (rc != 0)
        return 2;
    if (entries == 0)
        return 0;
    if (SLIBAppPrivUidPrivGet(uid, groups, count, application, address, &allowed) != 0)
        return 2;
    return allowed == TRUE ? 0 : 1;
}

int main(int argc, char **argv)
{
    gid_t groups[NGROUPS_MAX];
    int count = NGROUPS_MAX;

    if (argc != 3 || geteuid() == 0)
        return 2;
    const struct passwd *user = getpwnam(argv[1]);
    if (!user || user->pw_uid == 0)
        return 2;
    uid_t uid = user->pw_uid;
    if (getgrouplist(argv[1], user->pw_gid, groups, &count) < 0)
        return 2;
    const struct group *admins = getgrnam(SZ_ADMINGRP);
    if (!admins || admins->gr_gid != GID_ADMIN)
        return 2;

    for (int i = 0; i < count; ++i) {
        if (groups[i] == admins->gr_gid)
            return check_policy(uid, groups, count, argv[2]);
    }
    return 1;
}
