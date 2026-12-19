import type { Lang } from "./i18n";

export type LegalPage = "privacy" | "terms" | "dmca";

interface LegalViewProps {
  page: LegalPage;
  lang: Lang;
  onBack: () => void;
}

const CONTENT: Record<LegalPage, Record<Lang, { title: string; paragraphs: string[] }>> = {
  privacy: {
    zh: {
      title: "隐私政策",
      paragraphs: [
        "MediaKit 尊重并保护您的隐私。本服务无需注册或登录即可使用，我们不会在服务器端保存您下载的媒体文件，也不收集您的个人身份信息。",
        "为了提供“我的解析记录”快捷功能，您在本站解析过的链接标题与元数据会仅保存在您自己浏览器的本地存储（localStorage）中，您可以随时导出、删除单条或清空全部记录。",
        "本站可能使用 Google Analytics、Cloudflare Web Analytics 与 Google AdSense 等第三方统计和广告服务。这些服务可能会使用 Cookie 或类似技术来统计访问量与展示相关广告。您可以通过浏览器设置或访问 Google 广告设置页面随时管理或停用个性化广告 Cookie。"
      ]
    },
    en: {
      title: "Privacy Policy",
      paragraphs: [
        "MediaKit respects your privacy. No account or login is required, and we do not host or store any downloaded media files on our servers.",
        "For convenience, your parse history is stored locally in your own browser (localStorage) only, where you can export, remove individual entries, or clear everything at any time.",
        "We may use third-party analytics and advertising services such as Google Analytics, Cloudflare Web Analytics, and Google AdSense. These partners may use cookies to measure traffic and serve relevant ads. You can manage or opt out of personalized advertising through your browser or Google Ads Settings."
      ]
    },
    ja: {
      title: "プライバシーポリシー",
      paragraphs: [
        "MediaKit は利用者のプライバシーを尊重します。アカウント登録やログインは不要で、ダウンロードされた動画・画像ファイルをサーバーに保存したり、個人を特定できる情報を収集したりすることはありません。",
        "「解析履歴」機能のために保存されるリンクやタイトル等のメタデータは、ご利用のブラウザ内（localStorage）のみに保管されます。いつでも個別削除・JSON書き出し・全削除が可能です。",
        "本サイトでは、アクセス解析および広告配信のために Google Analytics、Cloudflare Web Analytics、Google AdSense 等の第三者サービスを利用する場合があります。Cookie の利用はブラウザ設定または Google 広告設定からいつでも管理・無効化できます。"
      ]
    }
  },
  terms: {
    zh: {
      title: "服务条款",
      paragraphs: [
        "MediaKit 仅作为公开网络链接的格式解析与个人备份辅助工具。使用本服务即表示您同意遵守所在地法律法规及目标内容平台的用户协议。",
        "您应确保对所保存的素材拥有合法使用权限（例如本人原创作品备份、已获授权素材或法律允许的个人学习与合理使用）。严禁将本服务用于任何侵犯他人著作权、肖像权或其他合法权益的商业或非法用途。",
        "本服务按“现状”免费提供，不保证所有外部链接永久可用，亦不对第三方平台的内容变更或服务中断承担责任。"
      ]
    },
    en: {
      title: "Terms of Service",
      paragraphs: [
        "MediaKit is provided strictly as a personal backup and format-inspection utility for publicly shared links. By using this site, you agree to comply with all applicable laws and the terms of the source platforms.",
        "You are solely responsible for ensuring you have the right to save and use any media (such as backing up your own creations or fair-use personal reference). Commercial redistribution or copyright infringement is strictly prohibited.",
        "This service is provided 'as is' without warranties of any kind regarding uptime or third-party platform availability."
      ]
    },
    ja: {
      title: "利用規約",
      paragraphs: [
        "MediaKit は、公開されているリンクの形式確認および個人的なバックアップを目的とした補助ツールです。本サービスを利用することで、適用される法令および各コンテンツプラットフォームの利用規約を遵守することに同意したものとみなします。",
        "保存するメディアについて正当な利用権限（自身のオリジナル作品のバックアップ、権利者の許諾、または法律で認められた私的利用の範囲等）を有することは利用者ご自身の責任となります。著作権・肖像権を侵害する行為や無断再配布は禁止します。",
        "本サービスは「現状有姿」で無償提供され、すべての外部リンクの永続的な利用可能性や第三者プラットフォームの仕様変更に対する動作を保証するものではありません。"
      ]
    }
  },
  dmca: {
    zh: {
      title: "版权声明与 DMCA",
      paragraphs: [
        "MediaKit 不存储、不托管、也不索引任何第三方受版权保护的音视频或图片文件。所有解析结果均实时指向原平台的公开地址。",
        "我们高度尊重原创作者与版权方的合法权益。如果您是版权所有者或其授权代理人，认为本工具的公开访问影响了您的合法权益，请将相关权利证明与具体链接发送至管理员邮箱（可通过项目主页联系），我们将在核实后第一时间屏蔽对应域名或内容。"
      ]
    },
    en: {
      title: "Copyright & DMCA Notice",
      paragraphs: [
        "MediaKit does not host, store, or archive any copyrighted media files. All links resolved by this tool point directly to publicly accessible third-party sources.",
        "We respect intellectual property rights. If you are a copyright owner or authorized agent and wish to request removal or domain blocking, please contact the site administrator with proof of ownership and the specific URLs so we can take prompt action."
      ]
    },
    ja: {
      title: "著作権・DMCA に関するお知らせ",
      paragraphs: [
        "MediaKit は、第三者の著作権で保護された動画・音声・画像ファイルを一切保存・ホスト・インデックス化していません。解析結果はすべて元プラットフォームの公開アドレスをリアルタイムに参照します。",
        "当社は創作者および著作権者の権利を尊重します。著作権者またはその正当な代理人の方で、特定ドメインやコンテンツの解析制限をご希望の場合は、権利証明と対象 URL を添えて管理者までご連絡ください。確認後、速やかに対応いたします。"
      ]
    }
  }
};

export function LegalView({ page, lang, onBack }: LegalViewProps) {
  const doc = CONTENT[page][lang];
  const backLabel = lang === "zh" ? "← 返回首页" : lang === "ja" ? "← トップへ戻る" : "← Back to Home";
  return (
    <article className="card legal-card">
      <button type="button" className="ghost-btn" onClick={onBack}>
        {backLabel}
      </button>
      <h1>{doc.title}</h1>
      {doc.paragraphs.map((p, idx) => (
        <p key={idx} className="legal-p">
          {p}
        </p>
      ))}
    </article>
  );
}
