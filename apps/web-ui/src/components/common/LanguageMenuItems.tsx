import { useTranslation } from 'react-i18next';
import { DropdownMenuRadioGroup, DropdownMenuRadioItem } from '@/components/ui/dropdown-menu';
import { changeLanguage, languageOptions } from '@/i18n';

export function LanguageMenuItems() {
  const { i18n, t } = useTranslation();

  return (
    <DropdownMenuRadioGroup value={i18n.resolvedLanguage} aria-label={t('language')}>
      {languageOptions.map(({ code, label }) => (
        <DropdownMenuRadioItem key={code} value={code} lang={code} onSelect={() => void changeLanguage(code)}>
          {label}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  );
}
