# Submit the plugin to the directory

The steps for the owner to list the published plugin in the directory of Anthropic. The portal and
its rules are described in [Submit your plugin](https://claude.com/docs/plugins/submit) and the
[pre-submission checklist](https://claude.com/docs/plugins/pre-submission-checklist).

The marketplace in this repository works without the directory
([decision 0030](decisions/0030-a-published-plugin-beside-the-add-on.md)).

## Before the submission

- A release of tgc with the Linux build is out, because the plugin names Linux as a supported
  system.
- The add-on check is green on the branch that the directory follows.
- The GitHub account with push access to the repository is connected on claude.ai, because the
  portal refuses to create a submission without it.

## In the portal

1. Open the [developer portal](https://claude.ai/directory/manage), select **Submit new**, then
   **Plugin bundle**.
2. Enter the source:
   - Repository: `overpas/tgc`
   - Plugin path: `plugin`
   - Branch or tag: empty, for the default branch
3. Select **Validate**. It also says if the name `tgc` is free.
4. Check the listing details. The portal takes the icon only at the first save or submission, so
   check the icon before you save.
5. Answer the data handling questions:

   | Question | Answer |
   |---|---|
   | Does the plugin read or store personal data? | No. |
   | Does it send data to other services? | No. tgc, a separate program, talks to Telegram. |
   | How long does it keep data? | It keeps nothing. |
   | Is it intended for people under 18? | No. |

6. Complete the compliance step, then submit for review.
7. When the version passes the checks, select **Publish** on the page of the plugin. It is not live
   before that.

## When the directory refuses a version

1. Open the **Review** tab of the plugin, which names each finding and its fix.
2. Fix the findings on the default branch and raise `version` in the manifest of the plugin.
3. When the icon changes, also select **Edit** and upload the new icon, because a new version does
   not change the listing details that the portal read at the submission.
4. Select **Submit latest version**, or wait for the scheduled check of the portal.

## When the plugin changes

This applies to the marketplace in this repository and to the directory.

Raise `version` in the manifest of the plugin with each change of the plugin, because installed
copies otherwise stay as they are.
