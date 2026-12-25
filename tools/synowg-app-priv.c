// Read the effective DSM application privilege via the DSM 7 SDK, including IP policy.
// Both the package CGI and the separately installed helper run this check unprivileged.
#include <grp.h>
#include <limits.h>
#include <pwd.h>
#include <synosdk/appprivilege.h>
#include <synosdk/group.h>
#include <unistd.h>

// Fixed exit codes only. Neither caller forwards the account, address or SDK output.
enum check_result {
    ALLOW = 0,
    POLICY_DENIED = 1,
    POLICY_LIST_ERROR = 2,
    NOT_ADMIN = 3,
    USER_ERROR = 4,
    GROUP_LIST_ERROR = 5,
    ADMIN_GROUP_ERROR = 6,
    POLICY_ALLOC_ERROR = 7,
    POLICY_LOOKUP_ERROR = 8,
    INVALID_CALL = 9
};

static int check_policy(uid_t uid, gid_t *groups, int count, const char *address)
{
    static const char application[] = "org.sudogeeker.SynoWG";
    BOOL allowed = FALSE;

    // With no rules at all, DSM's allUsers=false default is administrators only.
    // Once a policy exists, leave all user, group and address checks to DSM.
    PSLIBCDLIST rules = SLIBAppPrivDListAlloc();
    if (!rules)
        return POLICY_ALLOC_ERROR;
    int rc = SLIBAppPrivRuleListByApp(application, rules);
    unsigned int entries = rules->count;
    SLIBCDListFree(rules);
    if (rc != 0)
        return POLICY_LIST_ERROR;
    if (entries == 0)
        return ALLOW;
    if (SLIBAppPrivUidPrivGet(uid, groups, count, application, address, &allowed) != 0)
        return POLICY_LOOKUP_ERROR;
    return allowed == TRUE ? ALLOW : POLICY_DENIED;
}

int main(int argc, char **argv)
{
    gid_t groups[NGROUPS_MAX];
    int count = NGROUPS_MAX;

    if (argc != 3 || geteuid() == 0)
        return INVALID_CALL;
    const struct passwd *user = getpwnam(argv[1]);
    if (!user || user->pw_uid == 0)
        return USER_ERROR;
    uid_t uid = user->pw_uid;
    if (getgrouplist(argv[1], user->pw_gid, groups, &count) < 0)
        return GROUP_LIST_ERROR;
    const struct group *admins = getgrnam(SZ_ADMINGRP);
    if (!admins || admins->gr_gid != GID_ADMIN)
        return ADMIN_GROUP_ERROR;

    for (int i = 0; i < count; ++i) {
        if (groups[i] == admins->gr_gid)
            return check_policy(uid, groups, count, argv[2]);
    }
    return NOT_ADMIN;
}
